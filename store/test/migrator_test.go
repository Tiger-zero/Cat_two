package test

import (
	"os"
	"path/filepath"
	"testing"

	sqlitedriver "github.com/ncruces/go-sqlite3/driver"
	"github.com/stretchr/testify/require"

	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
	"github.com/usememos/memos/store/db"
)

func TestInitializeSQLiteSchemaAndRestart(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p := getTestingProfile(t)
	p.Personal = true
	p.InstanceURL = "https://notes.example.test"
	open := func() *store.Store {
		t.Helper()
		driver, err := db.NewDBDriver(p)
		require.NoError(t, err)
		st := store.New(driver, p)
		t.Cleanup(func() { _ = st.Close() })
		return st
	}
	first := open()
	require.ErrorContains(t, first.CheckSchemaCurrent(ctx), "not initialized")
	require.NoError(t, first.InitializeSchema(ctx))
	require.NoError(t, first.CheckSchemaCurrent(ctx))
	basic, err := first.GetInstanceBasicSetting(ctx)
	require.NoError(t, err)
	require.Equal(t, store.CurrentSchemaVersion, basic.GetSchemaVersion())
	access, err := first.GetInstanceAccessSetting(ctx)
	require.NoError(t, err)
	require.Equal(t, storepb.InstanceAccessMode_INSTANCE_ACCESS_MODE_PRIVATE, access.GetAccessMode())

	owner, err := createTestingHostUser(ctx, first)
	require.NoError(t, err)
	created, err := first.CreateMemo(ctx, &store.Memo{UID: "schema-restart", CreatorID: owner.ID, Content: "kept after restart", Visibility: store.Private})
	require.NoError(t, err)
	require.NotEmpty(t, created.BodyDigest)
	require.NoError(t, first.Close())

	second := open()
	require.NoError(t, second.InitializeSchema(ctx))
	require.NoError(t, second.CheckSchemaCurrent(ctx))
	memo, err := second.GetMemo(ctx, &store.FindMemo{ID: &created.ID})
	require.NoError(t, err)
	require.Equal(t, created.Content, memo.Content)
	require.Equal(t, created.BodyDigest, memo.BodyDigest)
}

const preHistoryFixture = `
	DROP TRIGGER snapshot_memo_content;
	DROP TRIGGER delete_memo_versions;
	DROP TABLE memo_version;`

const reviewOnlyFixture = preHistoryFixture + `
	UPDATE system_setting SET value = '{"schemaVersion":"26.12.27"}' WHERE name = 'BASIC';
	PRAGMA user_version = 261227;`

const preReviewFixture = preHistoryFixture + `
	DROP TABLE review_item;
	DROP TABLE review_day;`

const preCleanupFixture = preReviewFixture + `
	DROP TRIGGER queue_deleted_memo_body;
	DROP TRIGGER queue_changed_memo_body;
	DROP TABLE memo_body_cleanup;
	DROP TRIGGER queue_replaced_attachment;
	DROP INDEX idx_attachment_cleanup_uid;
	ALTER TABLE attachment_storage_cleanup RENAME COLUMN job_id TO attachment_id;
	DROP TABLE telegram_confirmation;`

func TestSQLiteMemoHistoryUpgrade(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p := getTestingProfile(t)
	before := openMemoBodyStore(t, p)
	historySchema := func(st *store.Store) string {
		t.Helper()
		var ddl string
		require.NoError(t, st.GetDriver().GetDB().QueryRowContext(ctx, `
			SELECT group_concat(sql ORDER BY name) FROM sqlite_schema WHERE tbl_name='memo_version'
			OR name IN ('snapshot_memo_content', 'delete_memo_versions')`).Scan(&ddl))
		return ddl
	}
	fresh := historySchema(before)
	db := before.GetDriver().GetDB()
	_, err := db.ExecContext(ctx, reviewOnlyFixture+`
		INSERT INTO review_day (user_id, day) VALUES (1, '2026-12-27');
		CREATE TRIGGER delete_memo_versions AFTER DELETE ON memo BEGIN SELECT 1; END;`)
	require.NoError(t, err)
	// A collision on the last trigger must roll back the entire upgrade.
	require.ErrorContains(t, before.InitializeSchema(ctx), "install memo history")
	require.ErrorContains(t, before.CheckSchemaCurrent(ctx), "upgrade")
	_, err = db.ExecContext(ctx, "DROP TRIGGER delete_memo_versions")
	require.NoError(t, err)
	require.NoError(t, before.Close())

	after := openMemoBodyStore(t, p)
	require.NoError(t, after.CheckSchemaCurrent(ctx))
	require.Equal(t, fresh, historySchema(after))
	var day string
	db = after.GetDriver().GetDB()
	require.NoError(t, db.QueryRowContext(ctx, "SELECT day FROM review_day").Scan(&day))
	require.Equal(t, "2026-12-27", day)
	_, err = db.ExecContext(ctx, "DROP TRIGGER snapshot_memo_content")
	require.NoError(t, err)
	require.ErrorIs(t, after.CheckSchemaCurrent(ctx), store.ErrUnsupportedSchema)
	require.ErrorIs(t, after.InitializeSchema(ctx), store.ErrUnsupportedSchema)
}

func TestSQLiteRejectsIncompleteReviewSchema(t *testing.T) {
	const itemColumns = `DROP TABLE review_item;
		CREATE TABLE review_item(user_id INTEGER NOT NULL, day TEXT NOT NULL, memo_id INTEGER NOT NULL,
			position INTEGER NOT NULL, state INTEGER NOT NULL DEFAULT 0, processed_ts INTEGER, `
	for name, damage := range map[string]string{
		"before history upgrade": reviewOnlyFixture + "DROP TABLE review_item",
		"missing item table":     "DROP TABLE review_item",
		"missing day table":      "DROP TABLE review_day",
		"missing item column":    "ALTER TABLE review_item DROP COLUMN processed_ts",
		"missing day key": `DROP TABLE review_day;
			CREATE TABLE review_day(user_id INTEGER NOT NULL, day TEXT NOT NULL, version INTEGER NOT NULL DEFAULT 1)`,
		"missing memo key":     itemColumns + "UNIQUE(user_id, day, position))",
		"missing position key": itemColumns + "PRIMARY KEY(user_id, day, memo_id))",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			st := openMemoBodyStore(t, getTestingProfile(t))
			db := st.GetDriver().GetDB()
			_, err := db.ExecContext(ctx, damage)
			require.NoError(t, err)
			// Both version markers and the schema must survive a rejected upgrade.
			snapshot := func() string {
				t.Helper()
				var result string
				require.NoError(t, db.QueryRowContext(ctx, `SELECT json_array(user_version, value, schema_version)
					FROM pragma_user_version(), system_setting, pragma_schema_version() WHERE name = 'BASIC'`).Scan(&result))
				return result
			}
			before := snapshot()
			require.ErrorIs(t, st.InitializeSchema(ctx), store.ErrUnsupportedSchema)
			require.ErrorIs(t, st.CheckSchemaCurrent(ctx), store.ErrUnsupportedSchema)
			require.Equal(t, before, snapshot())
		})
	}
}

func TestSQLiteDailyReviewUpgrade(t *testing.T) {
	for version, fixture := range map[string]string{
		"26.11.13": preCleanupFixture + "PRAGMA user_version = 261113;",
		"26.11.14": preReviewFixture + "PRAGMA user_version = 261114;",
	} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			p := getTestingProfile(t)
			reviewSchema := func(st *store.Store) string {
				t.Helper()
				var ddl string
				require.NoError(t, st.GetDriver().GetDB().QueryRowContext(ctx, `
					SELECT group_concat(sql ORDER BY name) FROM sqlite_schema WHERE tbl_name IN ('review_day', 'review_item')`).Scan(&ddl))
				return ddl
			}
			before := openMemoBodyStore(t, p)
			fresh := reviewSchema(before)
			// Fail on the second table, then retry. A partial upgrade would
			// leave review_day or the earlier cleanup migration installed.
			db := before.GetDriver().GetDB()
			_, err := db.ExecContext(ctx, fixture+"CREATE TABLE review_item (conflict INTEGER)")
			require.NoError(t, err)
			_, err = db.ExecContext(ctx, "UPDATE system_setting SET value = json_object('schemaVersion', ?) WHERE name = 'BASIC'", version)
			require.NoError(t, err)
			require.ErrorContains(t, before.InitializeSchema(ctx), "install daily review tables")
			require.ErrorContains(t, before.CheckSchemaCurrent(ctx), "upgrade")
			_, err = db.ExecContext(ctx, "DROP TABLE review_item")
			require.NoError(t, err)
			require.NoError(t, before.Close())

			after := openMemoBodyStore(t, p)
			require.NoError(t, after.CheckSchemaCurrent(ctx))
			require.Equal(t, fresh, reviewSchema(after))
			conn := after.GetDriver().GetDB()
			_, err = conn.ExecContext(ctx, `INSERT INTO review_day (user_id, day) VALUES (1, '2026-12-27');
				INSERT INTO review_item (user_id, day, memo_id, position) VALUES (1, '2026-12-27', 1, 0);`)
			require.NoError(t, err)
			for _, invalid := range []string{
				"INSERT INTO review_day (user_id, day) VALUES (1, '2026-12-27')",
				"INSERT INTO review_day (user_id, day) VALUES (1, '2026-02-29')",
				"INSERT INTO review_item (user_id, day, memo_id, position) VALUES (1, '2026-12-27', 1, 1)",
				"INSERT INTO review_item (user_id, day, memo_id, position) VALUES (1, '2026-12-27', 2, 0)",
				"UPDATE review_item SET state = 4",
			} {
				_, err := conn.ExecContext(ctx, invalid)
				require.Error(t, err, invalid)
			}
		})
	}
}

func TestSQLiteRemovesMemoArchiveStateOnUpgrade(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p := getTestingProfile(t)
	before := openMemoBodyStore(t, p)
	owner, err := createTestingHostUser(ctx, before)
	require.NoError(t, err)
	create := func(uid string) *store.Memo {
		t.Helper()
		memo, err := before.CreateMemo(ctx, &store.Memo{UID: uid, CreatorID: owner.ID, Content: uid, Visibility: store.Private})
		require.NoError(t, err)
		return memo
	}
	active, archived, trashed := create("active"), create("archived"), create("trashed")
	require.NoError(t, before.UpdateMemo(ctx, &store.UpdateMemo{ID: archived.ID, Pinned: new(true)}))
	_, err = before.ApplyMemoTrash(ctx, &store.MemoTrashMutation{MemoID: trashed.ID, ActorUserID: owner.ID, Action: store.MemoTrashMove, NowTs: 123})
	require.NoError(t, err)

	// Recreate the archived-memo schema and version stamps.
	_, err = before.GetDriver().GetDB().ExecContext(ctx, preCleanupFixture+`
		ALTER TABLE memo ADD COLUMN row_status TEXT NOT NULL
		CHECK (row_status IN ('NORMAL', 'ARCHIVED')) DEFAULT 'NORMAL';
		UPDATE memo SET row_status = 'ARCHIVED' WHERE uid IN ('archived', 'trashed');
		DROP INDEX idx_memo_owner_pinned_created;
		CREATE INDEX idx_memo_owner_pinned_created ON memo(creator_id, row_status, pinned DESC, created_ts DESC, id DESC)
			WHERE deleted_ts IS NULL;
		UPDATE system_setting SET value = '{"schemaVersion":"26.11.12","secretKey":"kept","payloadVersion":1}' WHERE name = 'BASIC';
		PRAGMA user_version = 261112;`)
	require.NoError(t, err)
	require.NoError(t, before.Close())

	after := openMemoBodyStore(t, p)
	require.NoError(t, after.InitializeSchema(ctx), "subsequent startup must be idempotent")
	basic, err := after.GetInstanceBasicSetting(ctx)
	require.NoError(t, err)
	require.Equal(t, store.CurrentSchemaVersion, basic.SchemaVersion)
	require.Equal(t, "kept", basic.SecretKey)
	require.EqualValues(t, 1, basic.PayloadVersion)
	memos, err := after.ListMemos(ctx, &store.FindMemo{Access: &store.MemoAccessScope{UserID: &owner.ID}, OrderByPinned: true})
	require.NoError(t, err)
	require.Equal(t, []int32{archived.ID, active.ID}, memoIDs(memos))
	require.Equal(t, archived.Content, memos[0].Content)
	require.Equal(t, archived.BodyDigest, memos[0].BodyDigest)
	require.Equal(t, archived.Revision+1, memos[0].Revision)
	require.True(t, memos[0].Pinned)
	bin, err := after.ListMemos(ctx, &store.FindMemo{CreatorID: &owner.ID, Trash: store.MemoTrashOnly})
	require.NoError(t, err)
	require.Equal(t, []int32{trashed.ID}, memoIDs(bin))
	require.Equal(t, int64(123), *bin[0].DeletedTs)
	_, err = after.ApplyMemoTrash(ctx, &store.MemoTrashMutation{MemoID: trashed.ID, ActorUserID: owner.ID, Action: store.MemoTrashRestore, NowTs: 124})
	require.NoError(t, err)
	restored, err := after.GetMemo(ctx, &store.FindMemo{ID: &trashed.ID})
	require.NoError(t, err)
	require.NotNil(t, restored)
	require.Equal(t, trashed.Content, restored.Content)
}

func TestSQLiteRejectsOlderDatabaseWithoutWriting(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p := getTestingProfile(t)
	legacy, err := sqlitedriver.Open(p.DSN)
	require.NoError(t, err)
	_, err = legacy.ExecContext(ctx, `
		CREATE TABLE system_setting (name TEXT NOT NULL, value TEXT NOT NULL);
		INSERT INTO system_setting VALUES ('BASIC', '{"schemaVersion":"26.11.11"}');
		CREATE TABLE memo (id INTEGER PRIMARY KEY, content TEXT);
		INSERT INTO memo (content) VALUES ('previous note');
	`)
	require.NoError(t, err)
	require.NoError(t, legacy.Close())

	before, err := os.ReadFile(p.DSN)
	require.NoError(t, err)
	noteFile := filepath.Join(p.Data, "preserve.md")
	require.NoError(t, os.WriteFile(noteFile, []byte("old note"), 0o600))
	driver, err := db.NewDBDriver(p)
	require.ErrorIs(t, err, store.ErrUnsupportedSchema)
	require.Nil(t, driver)

	after, err := os.ReadFile(p.DSN)
	require.NoError(t, err)
	require.Equal(t, before, after)
	content, err := os.ReadFile(noteFile)
	require.NoError(t, err)
	require.Equal(t, "old note", string(content))
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		require.NoFileExists(t, p.DSN+suffix)
	}
}

func TestSQLiteRejectsInconsistentSchemaStamp(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st := NewTestingStore(ctx, t)
	t.Cleanup(func() { require.NoError(t, st.Close()) })
	_, err := st.GetDriver().GetDB().ExecContext(ctx,
		"UPDATE system_setting SET value = ? WHERE name = 'BASIC'", `{"schemaVersion":"26.11.11"}`)
	require.NoError(t, err)
	require.ErrorIs(t, st.CheckSchemaCurrent(ctx), store.ErrUnsupportedSchema)
	require.ErrorIs(t, st.InitializeSchema(ctx), store.ErrUnsupportedSchema)
	var mark string
	err = st.GetDriver().GetDB().QueryRowContext(ctx, "SELECT value FROM system_setting WHERE name = 'BASIC'").Scan(&mark)
	require.NoError(t, err)
	require.JSONEq(t, `{"schemaVersion":"26.11.11"}`, mark)
}

func TestSQLiteRejectsMissingDatabaseWithRecoveryJournal(t *testing.T) {
	t.Parallel()
	p := getTestingProfile(t)
	journal := p.DSN + "-wal"
	original := []byte("existing recovery journal")
	require.NoError(t, os.WriteFile(journal, original, 0o600))

	driver, err := db.NewDBDriver(p)
	require.ErrorIs(t, err, store.ErrUnsupportedSchema)
	require.Nil(t, driver)
	require.NoFileExists(t, p.DSN)
	contents, err := os.ReadFile(journal)
	require.NoError(t, err)
	require.Equal(t, original, contents)
}
