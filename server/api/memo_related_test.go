package api

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/server/auth"
	"github.com/usememos/memos/store"
)

func TestListRelatedMemos(t *testing.T) {
	s := newIntegrationService(t)
	owner := createSpaceTestUser(t.Context(), t, s, "related", store.RoleUser)
	ctx := auth.ApplyToContext(t.Context(), &auth.AuthResult{Claims: &auth.UserClaims{UserID: owner.ID, SessionID: "browser"}})
	create := func(input *apipb.Memo) string {
		t.Helper()
		m, err := s.CreateMemo(ctx, &apipb.CreateMemoRequest{Memo: input})
		require.NoError(t, err)
		return m.Name
	}
	source := create(&apipb.Memo{Content: "source #work/reading"})
	ref := create(&apipb.Memo{Content: "**linked** #work/reading", Relations: []*apipb.MemoRelation{{
		Type: apipb.MemoRelation_REFERENCE, RelatedMemo: &apipb.MemoRelation_MemoRef{Name: source},
	}}})
	note := create(&apipb.Memo{Content: "annotation", AnnotationOf: source})
	tag := create(&apipb.Memo{Content: "other #work/reading"})
	req := &apipb.ListRelatedMemosRequest{Parent: source}
	_, err := s.ListRelatedMemos(userCtx(t.Context(), owner.ID), req)
	require.Equal(t, codes.Unauthenticated, status.Code(err))
	resp, err := s.ListRelatedMemos(ctx, req)
	require.NoError(t, err)
	require.Len(t, resp.Memos, 3)
	for i, name := range []string{ref, note, tag} {
		m := resp.Memos[i]
		require.Equal(t, name, m.Name)
		require.NotEmpty(t, m.Snippet)
		require.NotNil(t, m.CreateTime)
	}
	require.Equal(t, apipb.RelatedMemo_REFERENCE, resp.Memos[0].Reason)
	require.NotContains(t, resp.Memos[0].Snippet, "**")
	require.Equal(t, apipb.RelatedMemo_ANNOTATION, resp.Memos[1].Reason)
	require.Equal(t, apipb.RelatedMemo_SHARED_TAG, resp.Memos[2].Reason)
	require.Equal(t, []string{"work/reading"}, resp.Memos[2].SharedTags)

	req.HideSharedTags = true
	resp, err = s.ListRelatedMemos(ctx, req)
	require.NoError(t, err)
	// Both the reference and the annotation (which inherits the source tags) overlap.
	require.Empty(t, resp.Memos)
	_, err = s.DeleteMemo(ctx, &apipb.DeleteMemoRequest{Name: source})
	require.NoError(t, err)
	_, err = s.ListRelatedMemos(ctx, req)
	require.Equal(t, codes.NotFound, status.Code(err))
}
