package api

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/server/auth"
	"github.com/usememos/memos/store"
)

func TestMemoHistory(t *testing.T) {
	s := newIntegrationService(t)
	owner := createSpaceTestUser(t.Context(), t, s, "history-owner", store.RoleUser)
	ctx := auth.ApplyToContext(t.Context(), &auth.AuthResult{Claims: &auth.UserClaims{UserID: owner.ID, SessionID: "history"}})
	target, err := s.CreateMemo(ctx, &apipb.CreateMemoRequest{Memo: &apipb.Memo{Content: "reference"}})
	require.NoError(t, err)
	original, err := s.CreateMemo(ctx, &apipb.CreateMemoRequest{Memo: &apipb.Memo{Content: "A #old"}})
	require.NoError(t, err)
	list := &apipb.ListMemoVersionsRequest{Parent: original.Name, PageSize: 1}
	_, err = s.ListMemoVersions(userCtx(t.Context(), owner.ID), list)
	require.Equal(t, codes.Unauthenticated, status.Code(err))
	page, err := s.ListMemoVersions(ctx, list)
	require.NoError(t, err)
	require.Empty(t, page.Versions)

	file, err := s.CreateAttachment(ctx, &apipb.CreateAttachmentRequest{
		AttachmentId: "history-photo", Attachment: &apipb.Attachment{Filename: "photo.png", Type: "image/png", Content: []byte("image")},
	})
	require.NoError(t, err)
	second, err := s.UpdateMemo(ctx, &apipb.UpdateMemoRequest{
		ExpectedRevision: original.Revision,
		Memo: &apipb.Memo{Name: original.Name, Content: "B #new ![photo](/file/" + file.Name + ")",
			Attachments: []*apipb.Attachment{{Name: file.Name}},
			Relations:   []*apipb.MemoRelation{{Type: apipb.MemoRelation_REFERENCE, RelatedMemo: &apipb.MemoRelation_MemoRef{Name: target.Name}}},
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"content", "attachments", "relations"}},
	})
	require.NoError(t, err)
	page, err = s.ListMemoVersions(ctx, list)
	require.NoError(t, err)
	require.Len(t, page.Versions, 1)
	old := page.Versions[0]
	require.Empty(t, old.Content)
	require.NotNil(t, old.SnapshotTime)
	require.Zero(t, page.NextBeforeRevision)
	get := &apipb.GetMemoVersionRequest{Parent: original.Name, Revision: old.Revision}
	a, err := s.GetMemoVersion(ctx, get)
	require.NoError(t, err)
	require.Equal(t, original.Content, a.Content)
	require.True(t, a.CanRestore)
	restore := &apipb.UpdateMemoRequest{
		ExpectedRevision: second.Revision, Memo: &apipb.Memo{Name: original.Name, Content: a.Content},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"content"}},
	}
	current, err := s.UpdateMemo(ctx, restore)
	require.NoError(t, err)
	require.NotEqual(t, second.Revision, current.Revision)
	require.Equal(t, original.CreateTime.AsTime(), current.CreateTime.AsTime())
	require.Equal(t, original.Content, current.Content)
	require.Equal(t, original.Tags, current.Tags)
	require.Len(t, current.Attachments, 1)
	require.Equal(t, file.Name, current.Attachments[0].Name)
	requireMemoCreateRelation(t, current, apipb.MemoRelation_REFERENCE, target.Name)
	_, err = s.UpdateMemo(ctx, restore)
	require.Equal(t, codes.Aborted, status.Code(err))
	page, err = s.ListMemoVersions(ctx, list)
	require.NoError(t, err)
	require.Len(t, page.Versions, 1)
	require.Equal(t, page.Versions[0].Revision, page.NextBeforeRevision)
	list.BeforeRevision = page.NextBeforeRevision
	get.Revision = page.Versions[0].Revision
	last, err := s.ListMemoVersions(ctx, list)
	require.NoError(t, err)
	require.Len(t, last.Versions, 1)
	require.Equal(t, old.Revision, last.Versions[0].Revision)
	require.Zero(t, last.NextBeforeRevision)

	// A partial volume restore can leave a valid binding but no file. Even a
	// preview loaded before the loss must not authorize the subsequent write.
	ready, err := s.GetMemoVersion(ctx, get)
	require.NoError(t, err)
	require.True(t, ready.CanRestore)
	image, err := s.Store.GetAttachment(ctx, &store.FindAttachment{UID: new("history-photo")})
	require.NoError(t, err)
	require.NotNil(t, image)
	path := localAttachmentPath(s.Profile.Data, image.Reference)
	require.NoError(t, os.Rename(path, path+".offline"))
	restore.ExpectedRevision, restore.Memo.Content = current.Revision, ready.Content
	_, err = s.UpdateMemo(ctx, restore)
	require.Equal(t, codes.FailedPrecondition, status.Code(err))
	missing, err := s.GetMemoVersion(ctx, get)
	require.NoError(t, err)
	require.Equal(t, second.Content, missing.Content)
	require.False(t, missing.CanRestore)
	// A bound file missing on disk does not affect versions without that image.
	text, err := s.GetMemoVersion(ctx, &apipb.GetMemoVersionRequest{Parent: current.Name, Revision: old.Revision})
	require.NoError(t, err)
	require.True(t, text.CanRestore)
	unchanged, err := s.GetMemo(ctx, &apipb.GetMemoRequest{Name: current.Name})
	require.NoError(t, err)
	require.Equal(t, current.Revision, unchanged.Revision)
	require.Equal(t, current.Content, unchanged.Content)
	requireMemoCreateRelation(t, unchanged, apipb.MemoRelation_REFERENCE, target.Name)
	require.NoError(t, os.Rename(path+".offline", path))
	ready, err = s.GetMemoVersion(ctx, get)
	require.NoError(t, err)
	require.True(t, ready.CanRestore)

	// The old image is no longer bound. Only the original text can be copied.
	detached, err := s.UpdateMemo(ctx, &apipb.UpdateMemoRequest{
		Memo: &apipb.Memo{Name: current.Name}, ExpectedRevision: current.Revision,
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"attachments"}},
	})
	require.NoError(t, err)
	b, err := s.GetMemoVersion(ctx, get)
	require.NoError(t, err)
	require.Equal(t, second.Content, b.Content)
	require.False(t, b.CanRestore)
	restore.ExpectedRevision, restore.Memo.Content = detached.Revision, b.Content
	_, err = s.UpdateMemo(ctx, restore)
	require.Equal(t, codes.FailedPrecondition, status.Code(err))
	_, err = s.DeleteMemo(ctx, &apipb.DeleteMemoRequest{Name: original.Name})
	require.NoError(t, err)
	_, err = s.GetMemoVersion(ctx, get)
	require.Equal(t, codes.NotFound, status.Code(err))
	_, err = s.ListMemoVersions(ctx, list)
	require.Equal(t, codes.NotFound, status.Code(err))
}
