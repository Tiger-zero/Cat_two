package test

import (
	"context"
	"testing"
	"time"

	"github.com/lithammer/shortuuid/v4"
	"github.com/stretchr/testify/require"

	"github.com/usememos/memos/store"
)

func TestMemoRelationMutationRejectsCommentPersistence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ts := NewTestingStore(ctx, t)
	defer ts.Close()
	user, err := createTestingHostUser(ctx, ts)
	require.NoError(t, err)
	source, err := ts.CreateMemo(ctx, &store.Memo{UID: shortuuid.New(), CreatorID: user.ID, Content: "source", Visibility: store.Private})
	require.NoError(t, err)
	target, err := ts.CreateMemo(ctx, &store.Memo{UID: shortuuid.New(), CreatorID: user.ID, Content: "target", Visibility: store.Private})
	require.NoError(t, err)

	_, err = ts.UpsertMemoRelation(ctx, &store.MemoRelation{MemoID: source.ID, RelatedMemoID: target.ID, Type: store.MemoRelationComment})
	require.Error(t, err)
	err = ts.ApplyMemoMutation(ctx, &store.MemoMutation{
		MemoID:                    source.ID,
		MemoCreatorID:             user.ID,
		ExpectedMemoContent:       source.Content,
		ReplaceReferenceRelations: true,
		ReferenceRelations: []*store.MemoRelation{{
			MemoID: source.ID, RelatedMemoID: target.ID, Type: store.MemoRelationComment,
		}},
	})
	require.Error(t, err)

	relations, err := ts.ListMemoRelations(ctx, &store.FindMemoRelation{MemoID: &source.ID})
	require.NoError(t, err)
	require.Empty(t, relations)
}

func TestMemoAnnotationCreationAndLifecycle(t *testing.T) {
	f := newMemoMutationFixture(t)
	annotation := &store.Memo{UID: "annotation", CreatorID: f.peer.ID, Content: "An independent note", Visibility: store.Private}
	mutation := &store.MemoMutation{MemoCreate: annotation, AnnotationTargetID: &f.target.ID}
	require.ErrorIs(t, f.store.ApplyMemoMutation(f.ctx, mutation), store.ErrMemoPermissionDenied)
	annotation.CreatorID = f.owner.ID
	comment, err := f.store.CreateMemoComment(f.ctx, &store.Memo{UID: "comment", CreatorID: f.owner.ID, Content: "Reply", Visibility: store.Private}, f.target.ID, f.owner.ID)
	require.NoError(t, err)
	mutation.AnnotationTargetID = &comment.ID
	require.ErrorIs(t, f.store.ApplyMemoMutation(f.ctx, mutation), store.ErrMemoMutationConflict)
	mutation.AnnotationTargetID = &f.target.ID
	mutation.AnnotationTargetRevision = new(f.target.Revision + 1)
	require.ErrorIs(t, f.store.ApplyMemoMutation(f.ctx, mutation), store.ErrMemoRevisionConflict)
	mutation.AnnotationTargetRevision = &f.target.Revision
	require.NoError(t, f.store.ApplyMemoMutation(f.ctx, mutation))

	change := func(id int32, action store.MemoTrashAction) {
		t.Helper()
		_, err := f.store.ApplyMemoTrash(f.ctx, &store.MemoTrashMutation{MemoID: id, ActorUserID: f.owner.ID, Action: action, NowTs: time.Now().Unix()})
		require.NoError(t, err)
	}
	// Clearing normal references must not detach the annotation from its original.
	require.NoError(t, f.store.ApplyMemoMutation(f.ctx, &store.MemoMutation{
		MemoID: annotation.ID, MemoCreatorID: annotation.CreatorID, ExpectedMemoContent: annotation.Content, ReplaceReferenceRelations: true,
	}))
	find := &store.FindMemo{AnnotationTargetID: &f.target.ID, CreatorID: &f.owner.ID, ExcludeComments: true}
	memos, err := f.store.ListMemos(f.ctx, find)
	require.NoError(t, err)
	require.Len(t, memos, 1)
	require.Equal(t, annotation.ID, memos[0].ID)
	require.Nil(t, memos[0].ParentUID)
	remaining, err := f.store.ListMemoRelations(f.ctx, &store.FindMemoRelation{RelatedMemoIDList: []int32{f.target.ID}, ExcludeAnnotations: true})
	require.NoError(t, err)
	require.ElementsMatch(t, []*store.MemoRelation{
		{MemoID: f.memo.ID, RelatedMemoID: f.target.ID, Type: store.MemoRelationReference},
		{MemoID: comment.ID, RelatedMemoID: f.target.ID, Type: store.MemoRelationComment},
	}, remaining)

	// Simulate an inconsistent cross-author edge to verify read-side isolation.
	foreign, err := f.store.CreateMemo(f.ctx, &store.Memo{UID: "foreign-annotation", CreatorID: f.peer.ID, Content: "Private", Visibility: store.Private})
	require.NoError(t, err)
	_, err = f.store.GetDriver().GetDB().ExecContext(f.ctx,
		"INSERT INTO memo_relation (memo_id, related_memo_id, type) VALUES (?, ?, 'ANNOTATION')", foreign.ID, f.target.ID)
	require.NoError(t, err)
	checkCount := func(want int32) {
		t.Helper()
		target, err := f.store.GetMemo(f.ctx, &store.FindMemo{ID: &f.target.ID})
		require.NoError(t, err)
		require.NotNil(t, target)
		require.Equal(t, want, target.AnnotationCount)
	}
	checkCount(1)
	change(annotation.ID, store.MemoTrashMove)
	checkCount(0)
	change(annotation.ID, store.MemoTrashRestore)
	checkCount(1)

	change(f.target.ID, store.MemoTrashMove)
	another := &store.Memo{UID: "late-annotation", CreatorID: f.owner.ID, Content: "Too late", Visibility: store.Private}
	err = f.store.ApplyMemoMutation(f.ctx, &store.MemoMutation{MemoCreate: another, AnnotationTargetID: &f.target.ID})
	require.ErrorIs(t, err, store.ErrMemoMutationConflict)
	change(annotation.ID, store.MemoTrashMove)
	change(annotation.ID, store.MemoTrashRestore)
	change(f.target.ID, store.MemoTrashRestore)
	memos, err = f.store.ListMemos(f.ctx, find)
	require.NoError(t, err)
	require.Len(t, memos, 1)
	change(f.target.ID, store.MemoTrashMove)
	change(f.target.ID, store.MemoTrashPurge)
	relations, err := f.store.ListMemoRelations(f.ctx, &store.FindMemoRelation{MemoID: &annotation.ID})
	require.NoError(t, err)
	require.Empty(t, relations)
	survivor, err := f.store.GetMemo(f.ctx, &store.FindMemo{ID: &annotation.ID})
	require.NoError(t, err)
	require.NotNil(t, survivor)
	require.Equal(t, annotation.Content, survivor.Content)
}

func TestMemoRelationPagesAuthorizeBothEndpointsBeforeLimit(t *testing.T) {
	f := newMemoMutationFixture(t)
	root := f.next
	annotation := &store.Memo{UID: "owned-annotation", CreatorID: f.owner.ID, Content: "Visible", Visibility: store.Private}
	require.NoError(t, f.store.ApplyMemoMutation(f.ctx, &store.MemoMutation{MemoCreate: annotation, AnnotationTargetID: &root.ID}))
	foreign, err := f.store.CreateMemo(f.ctx, &store.Memo{UID: "foreign-endpoint", CreatorID: f.peer.ID, Content: "Hidden", Visibility: store.Public})
	require.NoError(t, err)
	trashed, err := f.store.CreateMemo(f.ctx, &store.Memo{UID: "trashed-endpoint", CreatorID: f.owner.ID, Content: "Deleted", Visibility: store.Private})
	require.NoError(t, err)
	for _, edge := range [][2]int32{
		{root.ID, f.memo.ID}, {root.ID, f.target.ID}, {annotation.ID, root.ID},
		{foreign.ID, root.ID}, {root.ID, foreign.ID}, {trashed.ID, root.ID}, {root.ID, trashed.ID},
	} {
		_, err := f.store.UpsertMemoRelation(f.ctx, &store.MemoRelation{MemoID: edge[0], RelatedMemoID: edge[1], Type: store.MemoRelationReference})
		require.NoError(t, err)
	}
	_, err = f.store.ApplyMemoTrash(f.ctx, &store.MemoTrashMutation{MemoID: trashed.ID, ActorUserID: f.owner.ID, Action: store.MemoTrashMove, NowTs: time.Now().Unix()})
	require.NoError(t, err)

	find := &store.FindMemoRelation{MemoIDList: []int32{root.ID}, Access: &store.MemoAccessScope{UserID: &f.owner.ID}, Limit: new(2)}
	first, err := f.store.ListMemoRelations(f.ctx, find)
	require.NoError(t, err)
	require.Equal(t, []*store.MemoRelation{
		{MemoID: annotation.ID, RelatedMemoID: root.ID, Type: store.MemoRelationAnnotation},
		{MemoID: annotation.ID, RelatedMemoID: root.ID, Type: store.MemoRelationReference},
	}, first)
	find.Offset = new(2)
	second, err := f.store.ListMemoRelations(f.ctx, find)
	require.NoError(t, err)
	require.Equal(t, []*store.MemoRelation{
		{MemoID: root.ID, RelatedMemoID: f.memo.ID, Type: store.MemoRelationReference},
		{MemoID: root.ID, RelatedMemoID: f.target.ID, Type: store.MemoRelationReference},
	}, second)
	find.Offset = new(4)
	end, err := f.store.ListMemoRelations(f.ctx, find)
	require.NoError(t, err)
	require.Empty(t, end)
}
