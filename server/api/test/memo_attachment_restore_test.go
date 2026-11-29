package test

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"

	apipb "github.com/usememos/memos/proto/gen/api"
)

func TestRestoreLivePhotoToEmptyInstancePreservesJPEGAndPair(t *testing.T) {
	source := NewTestService(t)
	t.Cleanup(source.Cleanup)
	target := NewTestService(t)
	t.Cleanup(target.Cleanup)
	u, err := source.CreateHostUser(t.Context(), "owner")
	require.NoError(t, err)
	v, err := target.CreateHostUser(t.Context(), "owner")
	require.NoError(t, err)
	from := source.CreateUserContext(t.Context(), u.ID)
	to := target.CreateUserContext(t.Context(), v.ID)
	gradient := image.NewNRGBA(image.Rect(0, 0, 151, 113))
	for y := range 113 {
		for x := range 151 {
			gradient.SetNRGBA(x, y, color.NRGBA{uint8(x*3 + y), uint8(x + y*2), uint8((x + y) * 5), 255})
		}
	}
	var photo bytes.Buffer
	require.NoError(t, jpeg.Encode(&photo, gradient, &jpeg.Options{Quality: 95}))
	var files []*apipb.Attachment
	for _, file := range []*apipb.Attachment{
		{Filename: "still.jpg", Type: "image/jpeg", Content: photo.Bytes(), MotionMedia: &apipb.MotionMedia{Family: apipb.MotionMediaFamily_APPLE_LIVE_PHOTO, Role: apipb.MotionMediaRole_STILL, GroupId: "pair1"}},
		{Filename: "clip.mov", Type: "video/quicktime", Content: []byte("paired movie bytes"), MotionMedia: &apipb.MotionMedia{Family: apipb.MotionMediaFamily_APPLE_LIVE_PHOTO, Role: apipb.MotionMediaRole_VIDEO, GroupId: "pair1"}},
	} {
		persisted, err := source.Service.CreateAttachment(from, &apipb.CreateAttachmentRequest{Attachment: file})
		require.NoError(t, err)
		files = append(files, persisted)
	}
	_, err = source.Service.CreateMemo(from, &apipb.CreateMemoRequest{Memo: &apipb.Memo{Content: "Photo", Attachments: files}})
	require.NoError(t, err)
	before := exportArchive(t, source, u)
	report, err := target.Service.ImportMemoExport(to, v, before, apipb.ImportMemosRequest_SKIP)
	require.NoError(t, err)
	require.EqualValues(t, 1, report.Created)
	require.Empty(t, report.Failures)
	require.Empty(t, report.Warnings)
	after := exportArchive(t, target, v)
	require.Len(t, after.Memos[0].Attachments, 2)
	for _, original := range before.Memos[0].Attachments {
		found := false
		for _, restored := range after.Memos[0].Attachments {
			if original.UID != restored.UID {
				continue
			}
			found = true
			ob, err := before.ReadAttachment(&original)
			require.NoError(t, err)
			rb, err := after.ReadAttachment(&restored)
			require.NoError(t, err)
			require.Equal(t, ob, rb)
			require.NotEmpty(t, original.MotionMedia)
			require.JSONEq(t, string(original.MotionMedia), string(restored.MotionMedia))
			require.Equal(t, original.SHA256, restored.SHA256)
		}
		require.True(t, found, "restored attachment %s", original.UID)
	}
	report, err = target.Service.ImportMemoExport(to, v, before, apipb.ImportMemosRequest_DUPLICATE)
	require.NoError(t, err)
	require.EqualValues(t, 1, report.Created)
	require.Empty(t, report.Failures)
	after = exportArchive(t, target, v)
	require.Len(t, after.Memos, 2)
	groups := make(map[string]bool)
	for _, note := range after.Memos {
		require.Len(t, note.Attachments, 2)
		roles := make([]apipb.MotionMediaRole, 0, 2)
		var group string
		for _, file := range note.Attachments {
			var motion apipb.MotionMedia
			require.NoError(t, protojson.Unmarshal(file.MotionMedia, &motion))
			require.NotEmpty(t, motion.GroupId)
			if group == "" {
				group = motion.GroupId
			}
			require.Equal(t, group, motion.GroupId)
			roles = append(roles, motion.Role)
		}
		require.ElementsMatch(t, []apipb.MotionMediaRole{apipb.MotionMediaRole_STILL, apipb.MotionMediaRole_VIDEO}, roles)
		groups[group] = true
	}
	require.Len(t, groups, 2)
}

func TestRestoreReplacesSameAttachmentUIDOnlyWhenMemoCommits(t *testing.T) {
	ts := NewTestService(t)
	t.Cleanup(ts.Cleanup)
	owner, err := ts.CreateHostUser(t.Context(), "owner")
	require.NoError(t, err)
	ctx := ts.CreateUserContext(t.Context(), owner.ID)
	type input = struct {
		uid, filename string
		content       []byte
	}
	restore := func(content string, files ...input) *apipb.ImportMemosReport {
		t.Helper()
		archive := readArchive(t, buildImportArchiveWithContent(t, owner.Username, content, files))
		report, err := ts.Service.ImportMemoExport(ctx, owner, archive, apipb.ImportMemosRequest_REPLACE)
		require.NoError(t, err)
		return report
	}
	check := func(wantNote, wantFile string) {
		t.Helper()
		archive := exportArchive(t, ts, owner)
		require.Len(t, archive.Memos, 1)
		record := archive.Memos[0]
		note, err := archive.Content(record)
		require.NoError(t, err)
		require.Equal(t, wantNote, string(note))
		require.Len(t, record.Attachments, 1)
		require.Equal(t, "samefile001", record.Attachments[0].UID)
		content, err := archive.ReadAttachment(&record.Attachments[0])
		require.NoError(t, err)
		require.Equal(t, wantFile, string(content))
	}
	original := input{"samefile001", "a.bin", []byte("first bytes")}
	changed := input{"samefile001", "a.bin", []byte("other bytes")}
	require.EqualValues(t, 1, restore("first", original).Created)
	require.EqualValues(t, 1, restore("invalid", changed, input{"newfile0002", ".invalid", []byte("incomplete")}).Failed)
	check("first", "first bytes")
	require.EqualValues(t, 1, restore("second", changed).Updated)
	check("second", "other bytes")
	require.EqualValues(t, 1, restore("first", original).Updated)
	check("first", "first bytes")
}
