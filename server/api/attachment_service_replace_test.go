package api

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/usememos/memos/internal/profile"
	"github.com/usememos/memos/internal/testutil"
	apipb "github.com/usememos/memos/proto/gen/api"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
	storedb "github.com/usememos/memos/store/db"
)

// A finish that committed a replacement but failed afterwards (the reload) can
// be retried by the client. The retry must report the attachment as it is, and
// never apply its upload again over a newer replacement.
func TestReplaceAttachmentRetryAfterCommitKeepsNewerReplacement(t *testing.T) {
	svc := newIntegrationService(t)
	t.Cleanup(svc.CloseUploads)
	user := createSpaceTestUser(context.Background(), t, svc, "artist", store.RoleUser)
	ctx := userCtx(context.Background(), user.ID)
	attachment, err := svc.CreateAttachment(ctx, &apipb.CreateAttachmentRequest{Attachment: &apipb.Attachment{
		Filename: "drawing.canvas.png", Type: "image/png", Content: testutil.BuildPNG(4, 4),
	}})
	require.NoError(t, err)

	replace := func(filename string, content []byte) *apipb.UploadAttachmentResponse {
		response, err := svc.UploadAttachment(ctx, &apipb.UploadAttachmentRequest{
			Upload: &apipb.UploadAttachmentRequest_Spec{Spec: &apipb.UploadAttachmentSpec{
				Attachment:        &apipb.Attachment{Filename: filename, Type: "image/png"},
				TotalSize:         int64(len(content)),
				ReplaceAttachment: attachment.Name,
			}},
			Data:        content,
			FinishWrite: true,
		})
		require.NoError(t, err)
		return response
	}
	first := testutil.BuildPNG(6, 6)
	older := replace("drawing-older.canvas.png", first)
	newer := replace("drawing-newer.canvas.png", testutil.BuildPNG(8, 8))

	// Make the older upload look like its finish failed after the commit.
	upload, err := svc.attachmentUploads.resume(older.UploadId, user.ID)
	require.NoError(t, err)
	upload.complete = false
	upload.mu.Unlock()

	retried, err := svc.UploadAttachment(ctx, &apipb.UploadAttachmentRequest{
		Upload:      &apipb.UploadAttachmentRequest_UploadId{UploadId: older.UploadId},
		WriteOffset: int64(len(first)),
		FinishWrite: true,
	})
	require.NoError(t, err)
	require.Equal(t, newer.Attachment.Filename, retried.Attachment.Filename, "the newer replacement stays")
	require.Equal(t, newer.Attachment.Size, retried.Attachment.Size)
}

func TestReplaceAttachmentRestoresMissingLegacyAbsoluteFile(t *testing.T) {
	svc := newIntegrationService(t)
	t.Cleanup(svc.CloseUploads)
	ctx := t.Context()
	user := createSpaceTestUser(ctx, t, svc, "artist", store.RoleUser)
	ownerCtx := userCtx(ctx, user.ID)
	const filename = "drawing.canvas.png"
	original := testutil.BuildPNG(4, 4)
	path := filepath.Join(t.TempDir(), filename)
	require.NoError(t, os.WriteFile(path, original, 0o644))
	previous, err := svc.Store.CreateAttachment(ctx, &store.Attachment{
		UID: "legacy-drawing", CreatorID: user.ID, Filename: filename, Type: "image/png", Size: int64(len(original)),
		StorageType: storepb.AttachmentStorageType_LOCAL, Reference: filepath.ToSlash(path),
	})
	require.NoError(t, err)
	content, err := svc.GetAttachmentBlob(ctx, previous)
	require.NoError(t, err)
	require.Equal(t, original, content)
	require.NoError(t, os.Remove(path))

	replacement := testutil.BuildPNG(6, 6)
	_, err = svc.UploadAttachment(ownerCtx, &apipb.UploadAttachmentRequest{
		Upload: &apipb.UploadAttachmentRequest_Spec{Spec: &apipb.UploadAttachmentSpec{
			Attachment:        &apipb.Attachment{Filename: filename, Type: "image/png"},
			TotalSize:         int64(len(replacement)),
			ReplaceAttachment: AttachmentNamePrefix + previous.UID,
		}},
		Data:        replacement,
		FinishWrite: true,
	})
	require.NoError(t, err)

	current, err := svc.Store.GetAttachment(ctx, &store.FindAttachment{UID: &previous.UID, GetBlob: true})
	require.NoError(t, err)
	require.Regexp(t, `^assets/[0-9]+_[0-9a-f-]+_drawing\.canvas\.png$`, current.Reference)
	require.Equal(t, storepb.AttachmentStorageType_LOCAL, current.StorageType)
	require.Nil(t, current.Blob)
	content, err = svc.GetAttachmentBlob(ctx, current)
	require.NoError(t, err)
	require.Equal(t, replacement, content)
}

// Multiple replacements of a single UID must retain independent cleanup jobs
// even when cleanup fails and the server restarts before it can retry.
func TestReplaceAttachmentCleanupSurvivesRestart(t *testing.T) {
	ctx := t.Context()
	p := &profile.Profile{Driver: "sqlite", Data: t.TempDir(), Personal: true}
	p.DSN = filepath.Join(p.Data, "memos.db")
	open := func() *APIService {
		driver, err := storedb.NewDBDriver(p)
		require.NoError(t, err)
		st := store.New(driver, p)
		require.NoError(t, st.InitializeSchema(ctx))
		t.Cleanup(func() { _ = st.Close() })
		return NewAPIService("test-secret", p, st)
	}
	svc := open()
	user := createSpaceTestUser(ctx, t, svc, "owner", store.RoleAdmin)
	actor := userCtx(ctx, user.ID)
	const filename = "drawing.canvas.png"
	att, err := svc.CreateAttachment(actor, &apipb.CreateAttachmentRequest{Attachment: &apipb.Attachment{
		Filename: filename, Type: "image/png", Content: testutil.BuildPNG(2, 2),
	}})
	require.NoError(t, err)
	uid, err := ExtractAttachmentUIDFromName(att.Name)
	require.NoError(t, err)
	path := func() string {
		row, err := svc.Store.GetAttachment(ctx, &store.FindAttachment{UID: &uid})
		require.NoError(t, err)
		return localPath(p.Data, row.Reference)
	}
	var oldPaths []string
	for _, size := range []int{4, 6} {
		oldPaths = append(oldPaths, path())
		content := testutil.BuildPNG(size, size)
		_, err = svc.UploadAttachment(store.WithDeleteAttachmentStorageFailpoint(actor), &apipb.UploadAttachmentRequest{
			Upload: &apipb.UploadAttachmentRequest_Spec{Spec: &apipb.UploadAttachmentSpec{
				Attachment: &apipb.Attachment{Filename: filename, Type: "image/png"}, TotalSize: int64(len(content)), ReplaceAttachment: att.Name,
			}}, Data: content, FinishWrite: true,
		})
		require.NoError(t, err)
	}
	live := path()
	for _, old := range oldPaths {
		require.FileExists(t, old)
		require.NotEqual(t, old, live)
	}
	svc.CloseUploads()
	require.NoError(t, svc.Store.Close())
	svc = open()
	t.Cleanup(svc.CloseUploads)
	require.NoError(t, svc.PurgeExpiredMemoTrash(ctx, time.Now().Add(time.Hour)))
	for _, old := range oldPaths {
		require.NoFileExists(t, old)
	}
	data, err := os.ReadFile(live)
	require.NoError(t, err)
	require.Equal(t, testutil.BuildPNG(6, 6), data)
}

func localPath(data, reference string) string {
	path := filepath.FromSlash(reference)
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(data, path)
}
