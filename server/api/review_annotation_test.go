package api

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/server/auth"
	"github.com/usememos/memos/store"
)

func TestCreateReviewAnnotation(t *testing.T) {
	s := newIntegrationService(t)
	owner := createSpaceTestUser(t.Context(), t, s, "annotator", store.RoleUser)
	ctx := auth.ApplyToContext(t.Context(), &auth.AuthResult{Claims: &auth.UserClaims{UserID: owner.ID, SessionID: "browser"}})
	source, err := s.CreateMemo(ctx, &apipb.CreateMemoRequest{Memo: &apipb.Memo{Content: "Earlier #one/two", CreateTime: timestamppb.New(time.Unix(1, 0))}})
	require.NoError(t, err)
	day, err := s.GetOrCreateDailyReview(ctx, &apipb.GetOrCreateDailyReviewRequest{})
	require.NoError(t, err)
	item, err := s.GetReviewItem(ctx, &apipb.GetReviewItemRequest{Day: day.Day, Memo: source.Name})
	require.NoError(t, err)
	req := &apipb.CreateReviewAnnotationRequest{Day: day.Day, ExpectedRevision: item.Memo.Revision, Create: &apipb.CreateMemoRequest{
		MemoId: "annotation", Idempotent: true, Memo: &apipb.Memo{Content: "Today", AnnotationOf: source.Name},
	}}
	_, err = s.CreateReviewAnnotation(userCtx(t.Context(), owner.ID), req)
	require.Equal(t, codes.Unauthenticated, status.Code(err))
	for _, change := range []func(*apipb.CreateReviewAnnotationRequest){
		func(r *apipb.CreateReviewAnnotationRequest) { r.Create.MemoId = "" },
		func(r *apipb.CreateReviewAnnotationRequest) { r.Create.Idempotent = false },
		func(r *apipb.CreateReviewAnnotationRequest) { r.Create.Memo.AnnotationOf = "" },
		func(r *apipb.CreateReviewAnnotationRequest) { r.ExpectedRevision = "" },
		func(r *apipb.CreateReviewAnnotationRequest) { r.Day = "" },
	} {
		invalid := proto.CloneOf(req)
		change(invalid)
		_, err = s.CreateReviewAnnotation(ctx, invalid)
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	}
	expired := proto.CloneOf(req)
	expired.Day = "2000-01-01"
	_, err = s.CreateReviewAnnotation(ctx, expired)
	require.Equal(t, codes.FailedPrecondition, status.Code(err))
	file, err := s.CreateAttachment(ctx, &apipb.CreateAttachmentRequest{Attachment: &apipb.Attachment{
		Filename: "photo.png", Type: "image/png", Content: []byte("test image"),
	}})
	require.NoError(t, err)
	req.Create.Memo.Attachments = []*apipb.Attachment{{Name: file.Name}}
	var group sync.WaitGroup
	var results [2]*apipb.CreateReviewAnnotationResponse
	var errs [2]error
	for i := range results {
		group.Go(func() {
			results[i], errs[i] = s.CreateReviewAnnotation(ctx, proto.CloneOf(req))
		})
	}
	group.Wait()
	for i, saved := range results {
		require.NoError(t, errs[i])
		require.Equal(t, "memos/annotation", saved.MemoName)
	}
	saved := results[0]
	unchanged, err := s.GetMemo(ctx, &apipb.GetMemoRequest{Name: source.Name})
	require.NoError(t, err)
	require.Equal(t, source.Content, unchanged.Content)
	require.Equal(t, source.Revision, unchanged.Revision)
	require.True(t, source.CreateTime.AsTime().Equal(unchanged.CreateTime.AsTime()))
	progress, err := s.GetOrCreateDailyReview(ctx, &apipb.GetOrCreateDailyReviewRequest{})
	require.NoError(t, err)
	require.Zero(t, progress.ProcessedCount)

	edit := func(name string) {
		t.Helper()
		_, err := s.UpdateMemo(ctx, &apipb.UpdateMemoRequest{Memo: &apipb.Memo{Name: name, Content: "Edited #new"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"content"}}})
		require.NoError(t, err)
	}
	edit(source.Name)
	stale := proto.CloneOf(req)
	stale.Create.MemoId = "late"
	stale.Create.Memo.Attachments = nil
	_, err = s.CreateReviewAnnotation(ctx, stale)
	require.Equal(t, codes.Aborted, status.Code(err))
	replay, err := s.CreateReviewAnnotation(ctx, req)
	require.NoError(t, err)
	require.Equal(t, saved.MemoName, replay.MemoName)
	children, err := s.ListMemos(ctx, &apipb.ListMemosRequest{AnnotationOf: source.Name})
	require.NoError(t, err)
	require.Len(t, children.Memos, 1)
	require.Len(t, children.Memos[0].Relations, 1)
	require.Len(t, children.Memos[0].Attachments, 1)
	require.Equal(t, file.Name, children.Memos[0].Attachments[0].Name)
	require.Equal(t, "Today\n\n#one/two", children.Memos[0].Content)
	requireMemoCreateRelation(t, children.Memos[0], apipb.MemoRelation_ANNOTATION, source.Name)
	changed := proto.CloneOf(req)
	changed.Create.Memo.Content = "Different"
	_, err = s.CreateReviewAnnotation(ctx, changed)
	require.Equal(t, codes.AlreadyExists, status.Code(err))
	edit(saved.MemoName)
	_, err = s.CreateReviewAnnotation(ctx, req)
	require.Equal(t, codes.AlreadyExists, status.Code(err))
}

// Simulate a prepared, but not yet committed, annotation racing the source's
// removal. Restoring the source must not make today's invalidated entry usable.
func TestReviewAnnotationChecksEligibilityAtCommit(t *testing.T) {
	s := newIntegrationService(t)
	owner := createSpaceTestUser(t.Context(), t, s, "review-commit", store.RoleUser)
	ctx := auth.ApplyToContext(t.Context(), &auth.AuthResult{Claims: &auth.UserClaims{UserID: owner.ID, SessionID: "browser"}})
	source, err := s.Store.CreateMemo(ctx, &store.Memo{UID: "review-target", CreatorID: owner.ID, CreatedTs: 1, Content: "original", Visibility: store.Private})
	require.NoError(t, err)
	day, err := s.GetOrCreateDailyReview(ctx, &apipb.GetOrCreateDailyReviewRequest{})
	require.NoError(t, err)
	input := &apipb.Memo{Content: "annotation", AnnotationOf: buildMemoName(source.UID)}
	prepare := func() *preparedMemoCreate {
		t.Helper()
		prepared, err := s.prepareMemoCreate(ctx, owner, input, "racing", false)
		require.NoError(t, err)
		prepared.reviewDay = day.Day
		return prepared
	}
	prepared := prepare()
	require.NoError(t, s.Store.UpdateMemo(ctx, &store.UpdateMemo{ID: source.ID, Content: new("updated")}))
	require.ErrorIs(t, s.createMemoWithMutation(ctx, owner, prepared, nil), store.ErrMemoRevisionConflict)
	prepared = prepare()
	trash := &store.MemoTrashMutation{MemoID: source.ID, ActorUserID: owner.ID, Action: store.MemoTrashMove, NowTs: time.Now().Unix()}
	_, err = s.Store.ApplyMemoTrash(ctx, trash)
	require.NoError(t, err)
	require.ErrorIs(t, s.createMemoWithMutation(ctx, owner, prepared, nil), store.ErrMemoMutationConflict)
	trash.Action = store.MemoTrashRestore
	_, err = s.Store.ApplyMemoTrash(ctx, trash)
	require.NoError(t, err)
	require.ErrorIs(t, s.createMemoWithMutation(ctx, owner, prepare(), nil), store.ErrMemoContextUnavailable)
	count, err := s.Store.CountUserMemos(ctx, owner.ID)
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
}

func TestReviewAnnotationReconcileAfterMidnight(t *testing.T) {
	s := newIntegrationService(t)
	owner := createSpaceTestUser(t.Context(), t, s, "late-reply", store.RoleUser)
	ctx := auth.ApplyToContext(t.Context(), &auth.AuthResult{Claims: &auth.UserClaims{UserID: owner.ID, SessionID: "browser"}})
	source, err := s.Store.CreateMemo(ctx, &store.Memo{UID: "source", CreatorID: owner.ID, CreatedTs: 1, Content: "original", Visibility: store.Private})
	require.NoError(t, err)
	yesterday := store.ReviewMidnight(time.Now()).AddDate(0, 0, -1)
	req := &apipb.CreateReviewAnnotationRequest{Day: yesterday.Format(time.DateOnly), ExpectedRevision: reviewMemoRevision(source), Create: &apipb.CreateMemoRequest{
		MemoId: "committed", Idempotent: true, Memo: &apipb.Memo{AnnotationOf: buildMemoName(source.UID), Content: "saved before midnight"},
	}}
	digest, err := memoCreationDigest(req.Create.MemoId, true, req)
	require.NoError(t, err)
	saved := &store.Memo{CreatorID: owner.ID, UID: req.Create.MemoId, CreatedTs: yesterday.Unix(), Content: req.Create.Memo.Content, Visibility: store.Private, CreationRequestDigest: digest}
	require.NoError(t, s.Store.ApplyMemoMutation(ctx, &store.MemoMutation{MemoCreate: saved, AnnotationTargetID: &source.ID}))
	replay, err := s.CreateReviewAnnotation(ctx, req)
	require.NoError(t, err)
	require.Equal(t, buildMemoName(saved.UID), replay.MemoName)
	// A missing source cannot authorize confirmation. Keep the ID conflict
	// distinct from a failed first submission so the browser retains its key.
	trash := &store.MemoTrashMutation{MemoID: source.ID, ActorUserID: owner.ID, Action: store.MemoTrashMove, NowTs: time.Now().Unix()}
	_, err = s.Store.ApplyMemoTrash(ctx, trash)
	require.NoError(t, err)
	_, err = s.CreateReviewAnnotation(ctx, req)
	require.Equal(t, codes.AlreadyExists, status.Code(err))
	trash.Action = store.MemoTrashRestore
	_, err = s.Store.ApplyMemoTrash(ctx, trash)
	require.NoError(t, err)
	_, err = s.DeleteMemo(ctx, &apipb.DeleteMemoRequest{Name: replay.MemoName})
	require.NoError(t, err)
	_, err = s.CreateReviewAnnotation(ctx, req)
	require.Equal(t, codes.AlreadyExists, status.Code(err))
}
