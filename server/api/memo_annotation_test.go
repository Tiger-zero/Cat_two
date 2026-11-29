package api

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/store"
)

func TestAnnotationInheritsTagsAndProjectsItsSource(t *testing.T) {
	ctx := t.Context()
	service := newIntegrationService(t)
	owner := createSpaceTestUser(ctx, t, service, "annotation-owner", store.RoleUser)
	user := userCtx(ctx, owner.ID)
	source, err := service.CreateMemo(user, &apipb.CreateMemoRequest{Memo: &apipb.Memo{Content: "Original text #工作/阅读 #blue"}})
	require.NoError(t, err)

	request := &apipb.CreateMemoRequest{
		MemoId: "annotation-1", Idempotent: true,
		Memo: &apipb.Memo{AnnotationOf: source.Name, Content: "Review #工作/阅读 #mine"},
	}
	note, err := service.CreateMemo(user, request)
	require.NoError(t, err)
	require.Equal(t, source.Name, note.AnnotationOf)
	require.Empty(t, note.GetParent())
	require.Equal(t, 1, strings.Count(note.Content, "#工作/阅读"))
	require.Equal(t, "Review #工作/阅读 #mine\n\n#blue", note.Content)
	require.ElementsMatch(t, []string{"工作", "工作/阅读", "blue", "mine"}, note.Tags)
	requireMemoCreateRelation(t, note, apipb.MemoRelation_ANNOTATION, source.Name)

	_, err = service.UpdateMemo(user, &apipb.UpdateMemoRequest{
		Memo: &apipb.Memo{Name: source.Name, Content: "Current text #new"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"content"}},
	})
	require.NoError(t, err)
	replayed, err := service.CreateMemo(user, request)
	require.NoError(t, err)
	require.Equal(t, note.Name, replayed.Name)
	require.Equal(t, note.Content, replayed.Content)

	_, err = service.SetMemoRelations(user, &apipb.SetMemoRelationsRequest{Name: note.Name})
	require.NoError(t, err)
	regularPage, err := service.ListMemos(user, &apipb.ListMemosRequest{Filter: `"mine" in tags`, PageSize: 1})
	require.NoError(t, err)
	require.Len(t, regularPage.Memos, 1)
	card := regularPage.Memos[0]
	require.Equal(t, source.Name, card.AnnotationOf)
	require.Len(t, card.Relations, 1)
	original := card.Relations[0].RelatedMemo
	require.Contains(t, original.Snippet, "Current text")
	require.Equal(t, source.CreateTime.AsTime(), original.CreateTime.AsTime())
	require.Equal(t, []string{"new"}, original.Tags)

	second, err := service.CreateMemo(user, &apipb.CreateMemoRequest{Memo: &apipb.Memo{AnnotationOf: source.Name, Content: "Second"}})
	require.NoError(t, err)
	nested, err := service.CreateMemo(user, &apipb.CreateMemoRequest{Memo: &apipb.Memo{AnnotationOf: note.Name, Content: "Nested"}})
	require.NoError(t, err)
	require.Equal(t, note.Name, nested.AnnotationOf)

	originalNote, err := service.GetMemo(user, &apipb.GetMemoRequest{Name: source.Name})
	require.NoError(t, err)
	require.EqualValues(t, 2, originalNote.AnnotationCount)
	require.Empty(t, originalNote.Relations)
	firstPage, err := service.ListMemos(user, &apipb.ListMemosRequest{AnnotationOf: source.Name, PageSize: 1})
	require.NoError(t, err)
	require.Len(t, firstPage.Memos, 1)
	require.NotEmpty(t, firstPage.NextPageToken)
	secondPage, err := service.ListMemos(user, &apipb.ListMemosRequest{AnnotationOf: source.Name, PageToken: firstPage.NextPageToken})
	require.NoError(t, err)
	require.Len(t, secondPage.Memos, 1)
	require.Empty(t, secondPage.NextPageToken)
	require.ElementsMatch(t, []string{note.Name, second.Name}, []string{firstPage.Memos[0].Name, secondPage.Memos[0].Name})
	edgePage, err := service.ListMemoRelations(user, &apipb.ListMemoRelationsRequest{Parent: source.Name, PageSize: 1})
	require.NoError(t, err)
	require.Len(t, edgePage.Relations, 1)
	require.NotEmpty(t, edgePage.NextPageToken)
	lastEdgePage, err := service.ListMemoRelations(user, &apipb.ListMemoRelationsRequest{Parent: source.Name, PageToken: edgePage.NextPageToken})
	require.NoError(t, err)
	require.Len(t, lastEdgePage.Relations, 1)
	require.Empty(t, lastEdgePage.NextPageToken)
	require.ElementsMatch(t, []string{note.Name, second.Name}, []string{edgePage.Relations[0].Memo.Name, lastEdgePage.Relations[0].Memo.Name})
	comments, err := service.ListMemoComments(user, &apipb.ListMemoCommentsRequest{Parent: source.Name})
	require.NoError(t, err)
	require.Empty(t, comments.Comments)

	_, err = service.DeleteMemo(user, &apipb.DeleteMemoRequest{Name: source.Name})
	require.NoError(t, err)
	withoutSource, err := service.GetMemo(user, &apipb.GetMemoRequest{Name: note.Name})
	require.NoError(t, err)
	require.Equal(t, note.Content, withoutSource.Content)
	require.Empty(t, withoutSource.AnnotationOf)
	require.Empty(t, withoutSource.Relations)
}

func TestAnnotationRequiresReadableSourceAndIndependentMemo(t *testing.T) {
	ctx := t.Context()
	service := newIntegrationService(t)
	owner := createSpaceTestUser(ctx, t, service, "annotation-source-owner", store.RoleUser)
	second := createSpaceTestUser(ctx, t, service, "annotation-other-user", store.RoleUser)
	author := userCtx(ctx, owner.ID)
	other := userCtx(ctx, second.ID)
	source, err := service.CreateMemo(author, &apipb.CreateMemoRequest{Memo: &apipb.Memo{Content: "Private source"}})
	require.NoError(t, err)
	_, err = service.CreateMemo(other, &apipb.CreateMemoRequest{Memo: &apipb.Memo{AnnotationOf: source.Name, Content: "Other author"}})
	require.Equal(t, codes.NotFound, status.Code(err))
	_, err = service.ListMemos(other, &apipb.ListMemosRequest{AnnotationOf: source.Name})
	require.Equal(t, codes.NotFound, status.Code(err))

	comment, err := service.CreateMemoComment(author, &apipb.CreateMemoCommentRequest{Parent: source.Name, Comment: &apipb.Memo{Content: "Comment"}})
	require.NoError(t, err)
	_, err = service.CreateMemo(author, &apipb.CreateMemoRequest{Memo: &apipb.Memo{AnnotationOf: comment.Name, Content: "Hidden target"}})
	require.Equal(t, codes.NotFound, status.Code(err))
	_, err = service.CreateMemoComment(author, &apipb.CreateMemoCommentRequest{Parent: source.Name, Comment: &apipb.Memo{AnnotationOf: source.Name, Content: "Mixed"}})
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = service.SetMemoRelations(author, &apipb.SetMemoRelationsRequest{Name: source.Name, Relations: []*apipb.MemoRelation{{
		Type: apipb.MemoRelation_ANNOTATION, RelatedMemo: &apipb.MemoRelation_MemoRef{Name: comment.Name},
	}}})
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	notes, err := service.ListMemos(author, &apipb.ListMemosRequest{})
	require.NoError(t, err)
	require.Len(t, notes.Memos, 1)
}
