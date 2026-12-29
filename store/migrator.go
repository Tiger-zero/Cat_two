package store

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	storepb "github.com/usememos/memos/proto/gen/store"
)

const (
	// SQLiteApplicationID identifies databases initialized by Cat_two.
	SQLiteApplicationID = 0x43543230
	// SQLiteFileVersion matches the current schema's durable SQLite header.
	SQLiteFileVersion = 261228
	// CurrentSchemaVersion identifies the supported fresh SQLite schema.
	CurrentSchemaVersion    = "26.12.28"
	preHistoryFileVersion   = 261227
	preHistorySchemaVersion = "26.12.27"
	preReviewFileVersion    = 261114
	preReviewSchemaVersion  = "26.11.14"
	preCleanupFileVersion   = 261113
	preCleanupSchemaVersion = "26.11.13"
	// The preceding single-account schema used a separate archive flag on memos.
	archiveFileVersion   = 261112
	archiveSchemaVersion = "26.11.12"
)

//go:embed migration/sqlite/LATEST.sql
var sqliteSchema string

//go:embed migration/sqlite/26.11.14.sql
var cleanupMigration string

//go:embed migration/sqlite/26.12.27.sql
var reviewMigration string

//go:embed migration/sqlite/26.12.28.sql
var historyMigration string

// ErrUnsupportedSchema indicates that the database requires a different version.
var ErrUnsupportedSchema = errors.New("unsupported Cat_two SQLite schema; use a separate empty data directory")

// InitializeSchema creates the database schema and settings on a fresh install.
// Supported single-account schemas are upgraded in one transaction.
func (s *Store) InitializeSchema(ctx context.Context) error {
	db := s.driver.GetDB()
	if err := s.prepareSQLiteSchema(ctx, db); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, "PRAGMA journal_mode = WAL"); err != nil {
		return errors.Wrap(err, "enable SQLite write-ahead logging")
	}
	return nil
}

func (s *Store) prepareSQLiteSchema(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "begin SQLite schema check")
	}
	defer tx.Rollback()
	initialized, err := sqliteSchemaExists(ctx, tx)
	if err != nil {
		return err
	}
	if initialized {
		fileVersion, err := readSQLiteSchemaVersion(ctx, tx)
		if err != nil || fileVersion == SQLiteFileVersion {
			return err
		}
		// Only the archive flag is removed. In particular, trashed notes retain
		// their deleted_ts, and file-backed bodies keep their IDs and digests.
		if fileVersion == archiveFileVersion {
			if _, err := tx.ExecContext(ctx, `DROP INDEX idx_memo_owner_pinned_created;
			ALTER TABLE memo DROP COLUMN row_status;
			CREATE INDEX idx_memo_owner_pinned_created ON memo(creator_id, pinned DESC, created_ts DESC, id DESC)
				WHERE deleted_ts IS NULL;`); err != nil {
				return errors.Wrap(err, "remove memo archive state")
			}
		}
		if fileVersion < preReviewFileVersion {
			if _, err := tx.ExecContext(ctx, cleanupMigration); err != nil {
				return errors.Wrap(err, "install storage cleanup and Telegram retry queues")
			}
		}
		if fileVersion < preHistoryFileVersion {
			if _, err := tx.ExecContext(ctx, reviewMigration); err != nil {
				return errors.Wrap(err, "install daily review tables")
			}
		}
		if _, err := tx.ExecContext(ctx, historyMigration); err != nil {
			return errors.Wrap(err, "install memo history")
		}
		if err := checkSQLiteObjects(ctx, tx, SQLiteFileVersion); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE system_setting
			SET value = json_set(json_remove(value, '$.schema_version'), '$.schemaVersion', ?) WHERE name = 'BASIC'`, CurrentSchemaVersion); err != nil {
			return errors.Wrap(err, "update SQLite schema setting")
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", SQLiteFileVersion)); err != nil {
			return errors.Wrap(err, "update SQLite header")
		}
		return errors.Wrap(tx.Commit(), "commit SQLite schema upgrade")
	}

	if _, err := tx.ExecContext(ctx, sqliteSchema); err != nil {
		return errors.Wrap(err, "initialize Cat_two SQLite schema")
	}
	if err := checkSQLiteObjects(ctx, tx, SQLiteFileVersion); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d; PRAGMA user_version = %d", SQLiteApplicationID, SQLiteFileVersion)); err != nil {
		return errors.Wrap(err, "stamp SQLite schema")
	}
	basic := &storepb.InstanceBasicSetting{SchemaVersion: CurrentSchemaVersion}
	value, err := protojson.Marshal(basic)
	if err != nil {
		return errors.Wrap(err, "encode SQLite schema version")
	}
	if err := s.driver.UpsertInstanceSettingTx(ctx, tx, &InstanceSetting{Name: storepb.InstanceSettingKey_BASIC.String(), Value: string(value)}); err != nil {
		return errors.Wrap(err, "store SQLite schema version")
	}
	access, err := protojson.Marshal(&storepb.InstanceAccessSetting{AccessMode: storepb.InstanceAccessMode_INSTANCE_ACCESS_MODE_PRIVATE})
	if err != nil {
		return errors.Wrap(err, "encode instance access mode")
	}
	if err := s.driver.UpsertInstanceSettingTx(ctx, tx, &InstanceSetting{Name: storepb.InstanceSettingKey_ACCESS.String(), Value: string(access)}); err != nil {
		return errors.Wrap(err, "initialize private instance access")
	}
	return errors.Wrap(tx.Commit(), "commit SQLite schema")
}

type schemaQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func sqliteSchemaExists(ctx context.Context, db schemaQueryer) (bool, error) {
	var exists bool
	err := db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM sqlite_schema WHERE name NOT GLOB 'sqlite_*')").Scan(&exists)
	return exists, errors.Wrap(err, "inspect SQLite schema")
}

// CheckSchemaCurrent checks the database without initializing it.
func (s *Store) CheckSchemaCurrent(ctx context.Context) error {
	db := s.driver.GetDB()
	initialized, err := sqliteSchemaExists(ctx, db)
	if err != nil {
		return err
	}
	if !initialized {
		return errors.New("the database is not initialized; start Cat_two once to create it")
	}
	fileVersion, err := readSQLiteSchemaVersion(ctx, db)
	if err != nil {
		return err
	}
	if fileVersion != SQLiteFileVersion {
		return errors.New("start Cat_two once to upgrade the SQLite schema")
	}
	return nil
}

// SupportsSQLiteFileVersion is shared with the pre-open SQLite header guard.
func SupportsSQLiteFileVersion(version uint32) bool {
	return sqliteSchemaVersion(version) != ""
}

// Keep the pre-open file guard and the BASIC setting check in sync.
func sqliteSchemaVersion(version uint32) string {
	switch version {
	case SQLiteFileVersion:
		return CurrentSchemaVersion
	case preHistoryFileVersion:
		return preHistorySchemaVersion
	case preReviewFileVersion:
		return preReviewSchemaVersion
	case preCleanupFileVersion:
		return preCleanupSchemaVersion
	case archiveFileVersion:
		return archiveSchemaVersion
	default:
		return ""
	}
}

func readSQLiteSchemaVersion(ctx context.Context, db schemaQueryer) (int, error) {
	var applicationID, fileVersion int
	err := db.QueryRowContext(ctx, "SELECT application_id, user_version FROM pragma_application_id(), pragma_user_version()").Scan(&applicationID, &fileVersion)
	if err != nil {
		return 0, errors.Wrap(err, "read SQLite schema marker")
	}
	expected := sqliteSchemaVersion(uint32(fileVersion))
	if applicationID != SQLiteApplicationID || expected == "" {
		return 0, ErrUnsupportedSchema
	}

	var value string
	if err := db.QueryRowContext(ctx, "SELECT value FROM system_setting WHERE name = 'BASIC'").Scan(&value); err != nil {
		return 0, errors.Wrap(ErrUnsupportedSchema, "schema version setting unavailable")
	}
	setting := &storepb.InstanceBasicSetting{}
	if err := protojson.Unmarshal([]byte(value), setting); err != nil || setting.SchemaVersion != expected {
		return 0, ErrUnsupportedSchema
	}
	if err := checkSQLiteObjects(ctx, db, fileVersion); err != nil {
		return 0, err
	}
	return fileVersion, nil
}

// Check the source before migration and the result before stamping the version.
func checkSQLiteObjects(ctx context.Context, db schemaQueryer, fileVersion int) error {
	if fileVersion >= preHistoryFileVersion {
		// Both the memo and its position must be unique within one user's day.
		var valid bool
		err := db.QueryRowContext(ctx, `SELECT
			(SELECT json_group_array(name ORDER BY pk) FILTER (WHERE pk > 0) = json_array('user_id','day')
				AND count(*) FILTER (WHERE name = 'version') = 1 FROM pragma_table_info('review_day'))
			AND (SELECT json_group_array(name ORDER BY pk) FILTER (WHERE pk > 0) = json_array('user_id','day','memo_id')
				AND count(*) FILTER (WHERE name IN ('position','state','processed_ts')) = 3 FROM pragma_table_info('review_item'))
			AND EXISTS (SELECT 1 FROM pragma_index_list('review_item') AS i
				WHERE i."unique" AND NOT i.partial AND (SELECT json_group_array(name ORDER BY seqno)
					FROM pragma_index_info(i.name)) = json_array('user_id','day','position'))`).Scan(&valid)
		if err != nil {
			return errors.Wrap(err, "inspect daily review schema")
		}
		if !valid {
			return errors.Wrap(ErrUnsupportedSchema, "incomplete daily review schema")
		}
	}
	// Refuse a damaged current schema before an edit can bypass the snapshot.
	if fileVersion == SQLiteFileVersion {
		var objects int
		err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema
			WHERE (type='table' AND name='memo_version') OR
			(type='trigger' AND tbl_name='memo' AND name IN ('snapshot_memo_content','delete_memo_versions'))`).Scan(&objects)
		if err != nil {
			return errors.Wrap(err, "inspect memo history schema")
		}
		if objects != 3 {
			return errors.Wrap(ErrUnsupportedSchema, "incomplete memo history schema")
		}
	}
	return nil
}
