package test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/usememos/memos/store"
)

func TestMemoHistorySurvivesBodySweepAndRestart(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p := getTestingProfile(t)
	p.Personal = true
	st := openMemoBodyStore(t, p)
	owner, err := createTestingHostUser(ctx, st)
	require.NoError(t, err)
	m, err := st.CreateMemo(ctx, &store.Memo{UID: "history", CreatorID: owner.ID, Content: "# 版本 A\n", Visibility: store.Private})
	require.NoError(t, err)
	oldFile := assertMemoBodyFile(t, st, m.ID, m.Content)
	require.NoError(t, st.UpdateMemo(ctx, &store.UpdateMemo{ID: m.ID, Pinned: new(true), UpdatedTs: new(int64(1))}))
	require.NoError(t, st.UpdateMemo(ctx, &store.UpdateMemo{ID: m.ID, Content: &m.Content}))
	require.NoError(t, st.UpdateMemo(ctx, &store.UpdateMemo{ID: m.ID, Content: new("B"), ExpectedRevision: new(int64(3))}))
	require.NoError(t, st.SweepMemoBodies(ctx))
	require.NoFileExists(t, oldFile)
	require.NoError(t, st.Close())

	st = openMemoBodyStore(t, p)
	first, err := st.GetMemoVersion(ctx, owner.ID, m.ID, 3)
	require.NoError(t, err)
	require.NotNil(t, first)
	require.Equal(t, m.Content, first.Content)
	require.WithinDuration(t, time.Now(), time.Unix(first.SnapshotTs, 0), time.Minute)
	update := &store.UpdateMemo{ID: m.ID, Content: &first.Content, ExpectedRevision: new(int64(3))}
	require.ErrorIs(t, st.UpdateMemo(ctx, update), store.ErrMemoRevisionConflict)
	update.ExpectedRevision = new(int64(4))
	require.NoError(t, st.UpdateMemo(ctx, update))
	assertMemoBodyFile(t, st, m.ID, m.Content)
	versions, err := st.ListMemoVersions(ctx, owner.ID, m.ID, 0, 1)
	require.NoError(t, err)
	require.Len(t, versions, 1)
	require.EqualValues(t, 4, versions[0].Revision)
	require.Empty(t, versions[0].Content)
	next, err := st.ListMemoVersions(ctx, owner.ID, m.ID, versions[0].Revision, 10)
	require.NoError(t, err)
	require.Len(t, next, 1)
	require.EqualValues(t, 3, next[0].Revision)
	previous, err := st.GetMemoVersion(ctx, owner.ID, m.ID, versions[0].Revision)
	require.NoError(t, err)
	require.NotNil(t, previous)
	require.Equal(t, "B", previous.Content)
}

func TestMemoHistoryWriteFailureRollsBackBindings(t *testing.T) {
	t.Parallel()
	f := newMemoMutationFixture(t)
	before := f.state()
	_, err := f.store.GetDriver().GetDB().ExecContext(f.ctx, `
		CREATE TRIGGER fail_snapshot BEFORE INSERT ON memo_version BEGIN SELECT RAISE(ABORT, 'snapshot full'); END;`)
	require.NoError(t, err)
	require.ErrorContains(t, f.store.ApplyMemoMutation(f.ctx, f.mutation()), "snapshot full")
	require.Equal(t, before, f.state())
}

func TestMemoHistoryVisibilityAndCleanup(t *testing.T) {
	t.Parallel()
	f := newMemoMutationFixture(t)
	ctx, st, id := f.ctx, f.store, f.memo.ID
	require.NoError(t, st.ApplyMemoMutation(ctx, f.mutation()))
	versions, err := st.ListMemoVersions(ctx, f.owner.ID, id, 0, 10)
	require.NoError(t, err)
	require.Len(t, versions, 1)
	rev := versions[0].Revision
	invisible := func(user, memo int32) {
		t.Helper()
		list, err := st.ListMemoVersions(ctx, user, memo, 0, 10)
		require.NoError(t, err)
		require.Empty(t, list)
		item, err := st.GetMemoVersion(ctx, user, memo, rev)
		require.NoError(t, err)
		require.Nil(t, item)
	}
	invisible(f.peer.ID, id)
	invisible(f.owner.ID, f.next.ID)
	now := time.Now()
	trash := func(action store.MemoTrashAction) {
		t.Helper()
		_, err := st.ApplyMemoTrash(ctx, &store.MemoTrashMutation{MemoID: id, ActorUserID: f.owner.ID, Action: action, NowTs: now.Unix()})
		require.NoError(t, err)
	}
	trash(store.MemoTrashMove)
	invisible(f.owner.ID, id)
	trash(store.MemoTrashRestore)
	item, err := st.GetMemoVersion(ctx, f.owner.ID, id, rev)
	require.NoError(t, err)
	require.NotNil(t, item)
	require.Equal(t, f.memo.Content, item.Content)

	db := st.GetDriver().GetDB()
	_, err = db.ExecContext(ctx, "UPDATE memo_version SET snapshot_ts = ? WHERE memo_id = ?", now.Add(-31*24*time.Hour).Unix(), id)
	require.NoError(t, err)
	invisible(f.owner.ID, id)
	require.NoError(t, st.UpdateMemo(ctx, &store.UpdateMemo{ID: id, Content: new("latest")}))
	require.NoError(t, st.PruneMemoVersions(ctx, now))
	var count int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM memo_version").Scan(&count))
	require.Equal(t, 1, count)
	trash(store.MemoTrashMove)
	trash(store.MemoTrashPurge)
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM memo_version").Scan(&count))
	require.Zero(t, count)
}
