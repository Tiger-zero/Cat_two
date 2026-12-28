package test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/usememos/memos/core/memoexport"
	"github.com/usememos/memos/internal/ratelimit"
	apipb "github.com/usememos/memos/proto/gen/api"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/server/api"
	"github.com/usememos/memos/store"
)

// archiveFixture is the state one user builds before exporting.
type archiveFixture struct {
	user        *store.User
	userCtx     context.Context
	photo       []byte
	parent      *apipb.Memo
	older       *apipb.Memo
	allMemoUIDs []string
}

func buildArchiveFixture(t *testing.T, ts *TestService, username string) *archiveFixture {
	t.Helper()
	ctx := context.Background()
	user, err := ts.CreateRegularUser(ctx, username)
	require.NoError(t, err)
	userCtx := ts.CreateUserContext(ctx, user.ID)

	photo := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 1, 2, 3, 4}
	attachment, err := ts.Service.CreateAttachment(userCtx, &apipb.CreateAttachmentRequest{
		AttachmentId: "photo0001",
		Attachment:   &apipb.Attachment{Filename: "white board.png", Type: "image/png", Content: photo},
	})
	require.NoError(t, err)

	referenced, err := ts.Service.CreateMemo(userCtx, &apipb.CreateMemoRequest{
		MemoId: "referenced1",
		Memo: &apipb.Memo{
			Content:    "Referenced memo #work",
			Visibility: apipb.Visibility_PRIVATE,
			CreateTime: timestamppb.New(mustTime(t, "2026-03-01T09:00:00Z")),
			UpdateTime: timestamppb.New(mustTime(t, "2026-03-01T09:30:00Z")),
		},
	})
	require.NoError(t, err)

	parent, err := ts.Service.CreateMemo(userCtx, &apipb.CreateMemoRequest{
		MemoId: "parent00001",
		Memo: &apipb.Memo{
			CreationChannel: "web",
			Content:         "# Whiteboard\n\nSee the photo. No trailing newline",
			Visibility:      apipb.Visibility_PRIVATE,
			Pinned:          true,
			CreateTime:      timestamppb.New(mustTime(t, "2026-03-02T14:05:11Z")),
			UpdateTime:      timestamppb.New(mustTime(t, "2026-03-02T14:20:47Z")),
			Attachments:     []*apipb.Attachment{{Name: attachment.Name}},
			Relations:       []*apipb.MemoRelation{{Type: apipb.MemoRelation_REFERENCE, RelatedMemo: &apipb.MemoRelation_MemoRef{Name: referenced.Name}}},
		},
	})
	require.NoError(t, err)
	// The saved location predates the removal of location writes from the memo API.
	parentUID := "parent00001"
	storedParent, err := ts.Store.GetMemo(ctx, &store.FindMemo{UID: &parentUID})
	require.NoError(t, err)
	require.NotNil(t, storedParent)
	storedParent.Payload.Location = &storepb.MemoPayload_Location{Placeholder: "Office", Latitude: 52.52, Longitude: 13.405}
	require.NoError(t, ts.Store.UpdateMemo(ctx, &store.UpdateMemo{ID: storedParent.ID, Payload: storedParent.Payload}))
	// Creation ignores pinned; pin the memo the way the client does.
	parent, err = ts.Service.UpdateMemo(userCtx, &apipb.UpdateMemoRequest{
		Memo:       &apipb.Memo{Name: parent.Name, Pinned: true, UpdateTime: timestamppb.New(mustTime(t, "2026-03-02T14:20:47Z"))},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"pinned", "update_time"}},
	})
	require.NoError(t, err)

	_, err = ts.Service.CreateMemoComment(userCtx, &apipb.CreateMemoCommentRequest{
		Parent:    parent.Name,
		CommentId: "comment0001",
		Comment: &apipb.Memo{
			Content:    "A comment",
			Visibility: apipb.Visibility_PRIVATE,
			CreateTime: timestamppb.New(mustTime(t, "2026-02-28T08:00:00Z")),
		},
	})
	require.NoError(t, err)

	const extraUID = "extra000001"
	_, err = ts.Service.CreateMemo(userCtx, &apipb.CreateMemoRequest{
		MemoId: extraUID,
		Memo: &apipb.Memo{
			Content: "An independent note", AnnotationOf: parent.Name,
			CreateTime: timestamppb.New(mustTime(t, "2026-01-01T00:00:00Z")),
		},
	})
	require.NoError(t, err)

	older, err := ts.Service.CreateMemo(userCtx, &apipb.CreateMemoRequest{
		MemoId: "oldernote01",
		Memo:   &apipb.Memo{Content: "Old note", Visibility: apipb.Visibility_PRIVATE},
	})
	require.NoError(t, err)
	olderUID := "oldernote01"
	olderRecord, err := ts.Store.GetMemo(ctx, &store.FindMemo{UID: &olderUID})
	require.NoError(t, err)
	legacyVisibility := store.Protected
	require.NoError(t, ts.Store.UpdateMemo(ctx, &store.UpdateMemo{ID: olderRecord.ID, Visibility: &legacyVisibility}))

	return &archiveFixture{
		user: user, userCtx: userCtx, photo: photo, parent: parent, older: older,
		allMemoUIDs: []string{"referenced1", "parent00001", "comment0001", extraUID, olderUID},
	}
}

func mustTime(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, value)
	require.NoError(t, err)
	return parsed
}

func readArchive(t *testing.T, data []byte) *memoexport.File {
	t.Helper()
	archive, err := memoexport.Read(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	return archive
}

func exportArchive(t *testing.T, ts *TestService, user *store.User) *memoexport.File {
	t.Helper()
	return readArchive(t, exportArchiveBytes(t, ts, user))
}

func exportArchiveBytes(t *testing.T, ts *TestService, user *store.User) []byte {
	t.Helper()
	var buffer bytes.Buffer
	require.NoError(t, ts.Service.WriteMemoExport(context.Background(), user, &buffer, time.Now()))
	return buffer.Bytes()
}

func archiveMemosByUID(archive *memoexport.File) map[string]*memoexport.Memo {
	byUID := make(map[string]*memoexport.Memo, len(archive.Memos))
	for _, memo := range archive.Memos {
		byUID[memo.UID] = memo
	}
	return byUID
}

func TestWriteMemoExport(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()
	fixture := buildArchiveFixture(t, ts, "exporter")

	// A legacy cross-user reference must omit the other user's memo and UID.
	ctx := context.Background()
	other, err := ts.CreateRegularUser(ctx, "someone-else")
	require.NoError(t, err)
	foreignMemo, err := ts.Store.CreateMemo(ctx, &store.Memo{
		UID: "foreign0001", CreatorID: other.ID, Content: "not yours", Visibility: store.Public,
	})
	require.NoError(t, err)
	parentUID := "parent00001"
	ownedMemo, err := ts.Store.GetMemo(ctx, &store.FindMemo{UID: &parentUID})
	require.NoError(t, err)
	_, err = ts.Store.UpsertMemoRelation(ctx, &store.MemoRelation{
		MemoID: ownedMemo.ID, RelatedMemoID: foreignMemo.ID, Type: store.MemoRelationReference,
	})
	require.NoError(t, err)

	archive := exportArchive(t, ts, fixture.user)
	require.Equal(t, memoexport.ScopeKindUser, archive.Manifest.Scope.Kind)
	require.Equal(t, "exporter", archive.Manifest.Scope.User.Username)
	require.Equal(t, &memoexport.Counts{Memos: 5, Attachments: 1}, archive.Manifest.Counts)
	require.Empty(t, archive.Warnings)
	require.Len(t, archive.Memos, 5)

	byUID := archiveMemosByUID(archive)
	for _, uid := range fixture.allMemoUIDs {
		require.Contains(t, byUID, uid)
		require.Equal(t, "exporter", byUID[uid].Creator)
	}

	parent := byUID["parent00001"]
	require.Equal(t, "web", parent.CreationChannel)
	require.Equal(t, "2026-03-02T14:05:11Z", parent.CreateTime)
	require.Equal(t, "2026-03-02T14:20:47Z", parent.UpdateTime)
	require.Equal(t, "NORMAL", parent.State)
	require.Equal(t, "PRIVATE", parent.Visibility)
	require.True(t, parent.Pinned)
	require.Equal(t, &memoexport.Location{Placeholder: "Office", Latitude: 52.52, Longitude: 13.405}, parent.Location)
	require.Equal(t, []memoexport.Relation{{Type: "REFERENCE", Memo: "referenced1"}}, parent.Relations)
	require.Empty(t, parent.Parent)
	content, err := archive.Content(parent)
	require.NoError(t, err)
	require.Equal(t, "# Whiteboard\n\nSee the photo. No trailing newline", string(content))
	require.Len(t, parent.Attachments, 1)
	entry := parent.Attachments[0]
	require.Equal(t, "photo0001", entry.UID)
	require.Equal(t, "white board.png", entry.Filename)
	require.Equal(t, "image/png", entry.Type)
	require.Equal(t, "attachments/photo0001/white board.png", entry.Path)
	digest := sha256.Sum256(fixture.photo)
	require.Equal(t, hex.EncodeToString(digest[:]), entry.SHA256)
	require.Equal(t, int64(len(fixture.photo)), entry.Size)
	photoBytes, err := archive.ReadAttachment(&entry)
	require.NoError(t, err)
	require.Equal(t, fixture.photo, photoBytes)

	comment := byUID["comment0001"]
	require.Equal(t, "parent00001", comment.Parent)
	require.Equal(t, "2026-02-28T08:00:00Z", comment.CreateTime)
	// The comment is older than its parent but must still follow it.
	require.Less(t, indexOfMemo(archive, "parent00001"), indexOfMemo(archive, "comment0001"))
	require.Equal(t, parentUID, byUID["extra000001"].AnnotationOf)
	require.Empty(t, byUID["extra000001"].Parent)
	require.Empty(t, byUID["extra000001"].Relations)
	require.Less(t, indexOfMemo(archive, parentUID), indexOfMemo(archive, "extra000001"))

	require.Equal(t, "NORMAL", byUID["oldernote01"].State)
	require.Equal(t, "PRIVATE", byUID["oldernote01"].Visibility)
	require.Equal(t, []string{"work"}, byUID["referenced1"].Tags)

	var selected bytes.Buffer
	require.NoError(t, ts.Service.WriteMemoExport(ctx, fixture.user, &selected, time.Now(), "comment0001"))
	selectedArchive := readArchive(t, selected.Bytes())
	require.Len(t, selectedArchive.Memos, 1)
	require.Equal(t, parentUID, selectedArchive.Memos[0].Parent, "an unselected parent owned by the author stays linked")

	selected.Reset()
	require.NoError(t, ts.Service.WriteMemoExport(ctx, fixture.user, &selected, time.Now(), "extra000001"))
	annotationOnly := readArchive(t, selected.Bytes())
	require.Len(t, annotationOnly.Memos, 1)
	require.Equal(t, parentUID, annotationOnly.Memos[0].AnnotationOf)
	// An unavailable source cannot discard the restored note or expose another account's memo.
	otherCtx := ts.CreateUserContext(ctx, other.ID)
	report, err := ts.Service.ImportMemoExport(otherCtx, other, annotationOnly, apipb.ImportMemosRequest_SKIP)
	require.NoError(t, err)
	require.EqualValues(t, 1, report.Created)
	require.Len(t, report.Warnings, 1)
	restored, err := ts.Service.ListMemos(otherCtx, &apipb.ListMemosRequest{Filter: `content.contains("An independent note")`})
	require.NoError(t, err)
	require.Len(t, restored.Memos, 1)
	require.Empty(t, restored.Memos[0].AnnotationOf)
}

func indexOfMemo(archive *memoexport.File, uid string) int {
	for index, memo := range archive.Memos {
		if memo.UID == uid {
			return index
		}
	}
	return -1
}

func TestImportMemoExportAnnotationOfComment(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()
	ctx := context.Background()
	user, err := ts.CreateRegularUser(ctx, "reader")
	require.NoError(t, err)
	userCtx := ts.CreateUserContext(ctx, user.ID)

	const timestamp = "2026-04-01T00:00:00Z"
	var buf bytes.Buffer
	writer := memoexport.NewWriter(&buf, mustTime(t, timestamp))
	require.NoError(t, writer.WriteManifest(&memoexport.Manifest{
		Format: memoexport.Format, FormatVersion: memoexport.FormatVersion,
		Generator: memoexport.Generator{Name: "test", Version: "1"}, ExportTime: timestamp,
		Scope: memoexport.Scope{Kind: memoexport.ScopeKindUser, User: &memoexport.ScopeUser{Username: user.Username}},
	}))
	for _, record := range []memoexport.Memo{
		{UID: "source00001"}, {UID: "comment0001", Parent: "source00001"}, {UID: "annotated01", AnnotationOf: "comment0001"},
	} {
		record.Creator, record.CreateTime, record.UpdateTime = user.Username, timestamp, timestamp
		record.State, record.Visibility, record.ContentPath = "NORMAL", "PRIVATE", memoexport.ContentPath(record.UID)
		require.NoError(t, writer.WriteMemo(&record, []byte("body of "+record.UID)))
	}
	require.NoError(t, writer.Close())
	report, err := ts.Service.ImportMemoExport(userCtx, user, readArchive(t, buf.Bytes()), apipb.ImportMemosRequest_SKIP)
	require.NoError(t, err)
	require.EqualValues(t, 3, report.Created)
	require.Len(t, report.Warnings, 1)
	require.Equal(t, "annotated01", report.Warnings[0].MemoUid)
	memo, err := ts.Service.GetMemo(userCtx, &apipb.GetMemoRequest{Name: "memos/annotated01"})
	require.NoError(t, err)
	require.Empty(t, memo.AnnotationOf)
	require.Equal(t, "body of annotated01", memo.Content)
}

func TestImportMemoExportIntoAnotherAccount(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()
	fixture := buildArchiveFixture(t, ts, "exporter")
	_, err := ts.Service.UpdateMemo(fixture.userCtx, &apipb.UpdateMemoRequest{
		Memo:       &apipb.Memo{Name: fixture.older.Name, Pinned: true},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"pinned"}},
	})
	require.NoError(t, err)
	archive := exportArchive(t, ts, fixture.user)

	ctx := context.Background()
	importer, err := ts.CreateRegularUser(ctx, "importer")
	require.NoError(t, err)
	importerCtx := ts.CreateUserContext(ctx, importer.ID)

	report, err := ts.Service.ImportMemoExport(importerCtx, importer, archive, apipb.ImportMemosRequest_SKIP)
	require.NoError(t, err)
	require.Equal(t, int32(5), report.Created)
	require.Zero(t, report.Updated)
	require.Zero(t, report.Skipped)
	require.Zero(t, report.Failed, "%v", report.Failures)
	require.Empty(t, report.Warnings)

	memos, err := ts.Store.ListMemos(ctx, &store.FindMemo{CreatorID: &importer.ID})
	require.NoError(t, err)
	require.Len(t, memos, 5)
	byContent := make(map[string]*store.Memo, len(memos))
	for _, memo := range memos {
		byContent[memo.Content] = memo
		// The exporter still owns every original UID, so each import got a fresh one.
		require.NotContains(t, fixture.allMemoUIDs, memo.UID)
		require.Equal(t, importer.ID, memo.CreatorID)
	}

	parent := byContent["# Whiteboard\n\nSee the photo. No trailing newline"]
	require.NotNil(t, parent)
	require.Equal(t, "web", parent.Payload.GetCreationChannel())
	require.True(t, parent.Pinned)
	require.Equal(t, store.Private, parent.Visibility)
	require.Equal(t, mustTime(t, "2026-03-02T14:05:11Z").Unix(), parent.CreatedTs)
	require.Equal(t, mustTime(t, "2026-03-02T14:20:47Z").Unix(), parent.UpdatedTs)
	require.Equal(t, "Office", parent.Payload.GetLocation().GetPlaceholder())
	require.InDelta(t, 52.52, parent.Payload.GetLocation().GetLatitude(), 0.0001)

	comment := byContent["A comment"]
	require.NotNil(t, comment)
	require.NotNil(t, comment.ParentUID)
	require.Equal(t, parent.UID, *comment.ParentUID)

	referenced := byContent["Referenced memo #work"]
	require.NotNil(t, referenced)
	require.Empty(t, referenced.Payload.GetCreationChannel(), "older archives can omit the channel")
	require.Equal(t, []string{"work"}, referenced.Payload.GetTags())
	relations, err := ts.Store.ListMemoRelations(ctx, &store.FindMemoRelation{MemoID: &parent.ID})
	require.NoError(t, err)
	var references []*store.MemoRelation
	for _, relation := range relations {
		if relation.Type == store.MemoRelationReference {
			references = append(references, relation)
		}
	}
	require.Len(t, references, 1)
	require.Equal(t, referenced.ID, references[0].RelatedMemoID)

	annotation := byContent["An independent note"]
	require.NotNil(t, annotation)
	restoredAnnotation, err := ts.Service.GetMemo(importerCtx, &apipb.GetMemoRequest{Name: "memos/" + annotation.UID})
	require.NoError(t, err)
	require.Equal(t, "memos/"+parent.UID, restoredAnnotation.AnnotationOf)

	older := byContent["Old note"]
	require.NotNil(t, older)
	require.True(t, older.Pinned)
	require.EqualValues(t, 1, older.Revision, "pinning is part of the initial write")
	require.Equal(t, store.Private, older.Visibility)

	attachments, err := ts.Store.ListAttachments(ctx, &store.FindAttachment{MemoID: &parent.ID})
	require.NoError(t, err)
	require.Len(t, attachments, 1)
	require.Equal(t, "white board.png", attachments[0].Filename)
	require.Equal(t, importer.ID, attachments[0].CreatorID)
	require.NotEqual(t, "photo0001", attachments[0].UID, "the exporter still owns the original attachment UID")
	blob, err := ts.Service.GetAttachmentBlob(ctx, attachments[0])
	require.NoError(t, err)
	require.Equal(t, fixture.photo, blob)
}

func TestImportMemoExportRemapsManagedImages(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()
	ctx := context.Background()
	owner, err := ts.CreateRegularUser(ctx, "inline-image-owner")
	require.NoError(t, err)
	ownerCtx := ts.CreateUserContext(ctx, owner.ID)
	image := createTestImageAttachment(ownerCtx, t, ts, "photo.png")
	oldUID, err := api.ExtractAttachmentUIDFromName(image.Name)
	require.NoError(t, err)
	const attachmentPath = "/file/attachments/"
	originalPath := attachmentPath + oldUID

	// Every occurrence after this point uses the original bytes or source
	// origin even when the actual inline image has to use a different UID.
	untouched := "![external](https://cdn.example.org" + originalPath + ")\n" +
		"[link][shared]\n`![code](" + originalPath + ")`\n" +
		"```md\n![fenced](" + originalPath + ")\n```\n\n"
	const sharedTitle = ` "Shared photo"`
	content := func(imagePath, sharedSyntax string) string {
		return "![relative](<" + imagePath + `/photo.png> "Title")` + "\n" +
			"![absolute](http://localhost:8080" + imagePath + ")\n" +
			"![ref][only-image]\n![shared image]" + sharedSyntax + "\n" + untouched +
			"[only-image]: " + imagePath + "\n" +
			"[shared]: " + originalPath + sharedTitle
	}
	original, err := ts.Service.CreateMemo(ownerCtx, &apipb.CreateMemoRequest{Memo: &apipb.Memo{
		Content:     content(originalPath, "[shared]"),
		Attachments: []*apipb.Attachment{{Name: image.Name}},
	}})
	require.NoError(t, err)
	archive := exportArchive(t, ts, owner)
	other, err := ts.CreateRegularUser(ctx, "inline-image-importer")
	require.NoError(t, err)
	for _, tc := range []struct {
		name   string
		user   *store.User
		policy apipb.ImportMemosRequest_ConflictPolicy
	}{
		{"duplicate into same account", owner, apipb.ImportMemosRequest_DUPLICATE},
		{"restore into other account", other, apipb.ImportMemosRequest_SKIP},
	} {
		t.Run(tc.name, func(t *testing.T) {
			userCtx := ts.CreateUserContext(ctx, tc.user.ID)
			report, err := ts.Service.ImportMemoExport(userCtx, tc.user, archive, tc.policy)
			require.NoError(t, err)
			require.Zero(t, report.Failed, "%v", report.Failures)
			require.EqualValues(t, 1, report.Created)
			memos, err := ts.Store.ListMemos(ctx, &store.FindMemo{CreatorID: &tc.user.ID})
			require.NoError(t, err)
			var imported []*store.Memo
			for _, memo := range memos {
				if "memos/"+memo.UID != original.Name {
					imported = append(imported, memo)
				}
			}
			require.Len(t, imported, 1)
			copy := imported[0]
			attachments, err := ts.Store.ListAttachments(ctx, &store.FindAttachment{MemoID: &copy.ID})
			require.NoError(t, err)
			require.Len(t, attachments, 1)
			require.Equal(t, tc.user.ID, attachments[0].CreatorID)
			require.NotEqual(t, oldUID, attachments[0].UID)
			newPath := attachmentPath + attachments[0].UID
			require.Equal(t, content(newPath, "(<"+newPath+">"+sharedTitle+")"), copy.Content)
			require.True(t, copy.Payload.GetProperty().GetHasInlineImage())
		})
	}
	note, err := ts.Service.GetMemo(ownerCtx, &apipb.GetMemoRequest{Name: original.Name})
	require.NoError(t, err)
	require.Equal(t, original.Content, note.Content)
	require.Len(t, note.Attachments, 1)
	require.Equal(t, image.Name, note.Attachments[0].Name)
}

func TestPlanMemoImport(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()
	fixture := buildArchiveFixture(t, ts, "owner")
	archive := exportArchive(t, ts, fixture.user)
	ctx := context.Background()

	// Delete one memo so its UID is free, and let another account take one.
	_, err := ts.Service.DeleteMemo(fixture.userCtx, &apipb.DeleteMemoRequest{Name: fixture.older.Name})
	require.NoError(t, err)
	olderUID, err := api.ExtractMemoUIDFromName(fixture.older.Name)
	require.NoError(t, err)
	trashed, err := ts.Store.GetMemo(ctx, &store.FindMemo{UID: &olderUID, Trash: store.MemoTrashOnly})
	require.NoError(t, err)
	require.NotNil(t, trashed)
	_, err = ts.Store.ApplyMemoTrash(ctx, &store.MemoTrashMutation{MemoID: trashed.ID, ActorUserID: fixture.user.ID, Action: store.MemoTrashPurge, NowTs: time.Now().Unix()})
	require.NoError(t, err)
	other, err := ts.CreateRegularUser(ctx, "other")
	require.NoError(t, err)
	otherCtx := ts.CreateUserContext(ctx, other.ID)
	stranger, err := ts.CreateRegularUser(ctx, "stranger")
	require.NoError(t, err)
	_, err = ts.Service.CreateMemo(ts.CreateUserContext(ctx, stranger.ID), &apipb.CreateMemoRequest{
		MemoId: "oldernote01", Memo: &apipb.Memo{Content: "took the uid", Visibility: apipb.Visibility_PRIVATE},
	})
	require.NoError(t, err)

	plan, err := ts.Service.PlanMemoImport(fixture.userCtx, fixture.user, archive)
	require.NoError(t, err)
	require.Equal(t, int32(5), plan.MemoCount)
	require.Equal(t, int32(4), plan.Existing)
	require.Equal(t, int32(1), plan.Renamed)
	require.Zero(t, plan.New)

	plan, err = ts.Service.PlanMemoImport(otherCtx, other, archive)
	require.NoError(t, err)
	require.Zero(t, plan.Existing)
	require.Equal(t, int32(5), plan.Renamed)
	require.Zero(t, plan.New)
}

func TestImportMemoExportConflictPolicies(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()
	fixture := buildArchiveFixture(t, ts, "owner")
	data := exportArchiveBytes(t, ts, fixture.user)
	ctx := context.Background()
	openArchive := func() *memoexport.File { return readArchive(t, data) }
	countOwn := func() int {
		memos, err := ts.Store.ListMemos(ctx, &store.FindMemo{CreatorID: &fixture.user.ID})
		require.NoError(t, err)
		return len(memos)
	}

	t.Run("skip is idempotent", func(t *testing.T) {
		report, err := ts.Service.ImportMemoExport(fixture.userCtx, fixture.user, openArchive(), apipb.ImportMemosRequest_SKIP)
		require.NoError(t, err)
		require.Equal(t, int32(5), report.Skipped)
		require.Zero(t, report.Created+report.Updated+report.Failed)
		require.Equal(t, 5, countOwn())
	})

	t.Run("replace updates in place", func(t *testing.T) {
		// Change the memo on the instance, then bring the archive back.
		_, err := ts.Service.UpdateMemo(fixture.userCtx, &apipb.UpdateMemoRequest{
			Memo:       &apipb.Memo{Name: fixture.parent.Name, Content: "edited after export", Pinned: false},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"content", "pinned"}},
		})
		require.NoError(t, err)

		incoming := openArchive()
		archiveMemosByUID(incoming)["parent00001"].CreationChannel = "telegram"
		archiveMemosByUID(incoming)["extra000001"].AnnotationOf = "referenced1"
		report, err := ts.Service.ImportMemoExport(fixture.userCtx, fixture.user, incoming, apipb.ImportMemosRequest_REPLACE)
		require.NoError(t, err)
		require.Equal(t, int32(5), report.Updated, "%v", report.Failures)
		require.Zero(t, report.Failed)
		require.Equal(t, 5, countOwn())

		uid := "parent00001"
		restored, err := ts.Store.GetMemo(ctx, &store.FindMemo{UID: &uid})
		require.NoError(t, err)
		versions, err := ts.Store.ListMemoVersions(ctx, fixture.user.ID, restored.ID, 0, 1)
		require.NoError(t, err)
		require.Len(t, versions, 1)
		before, err := ts.Store.GetMemoVersion(ctx, fixture.user.ID, restored.ID, versions[0].Revision)
		require.NoError(t, err)
		require.NotNil(t, before)
		require.Equal(t, "edited after export", before.Content)
		require.Equal(t, "web", restored.Payload.GetCreationChannel(), "replacement retains the existing memo's provenance")
		require.Equal(t, "# Whiteboard\n\nSee the photo. No trailing newline", restored.Content)
		require.True(t, restored.Pinned)
		require.Equal(t, mustTime(t, "2026-03-02T14:20:47Z").Unix(), restored.UpdatedTs)
		attachments, err := ts.Store.ListAttachments(ctx, &store.FindAttachment{MemoID: &restored.ID})
		require.NoError(t, err)
		require.Len(t, attachments, 1, "the bound attachment is kept, not duplicated")
		require.Equal(t, "photo0001", attachments[0].UID)
		require.Len(t, report.Warnings, 1)
		annotation, err := ts.Service.GetMemo(fixture.userCtx, &apipb.GetMemoRequest{Name: "memos/extra000001"})
		require.NoError(t, err)
		require.Equal(t, fixture.parent.Name, annotation.AnnotationOf)
	})

	t.Run("duplicate creates copies", func(t *testing.T) {
		report, err := ts.Service.ImportMemoExport(fixture.userCtx, fixture.user, openArchive(), apipb.ImportMemosRequest_DUPLICATE)
		require.NoError(t, err)
		require.Equal(t, int32(5), report.Created, "%v", report.Failures)
		require.Zero(t, report.Failed)
		require.Equal(t, 10, countOwn())

		memos, err := ts.Store.ListMemos(ctx, &store.FindMemo{CreatorID: &fixture.user.ID})
		require.NoError(t, err)
		var copies []*store.Memo
		for _, memo := range memos {
			if memo.Content == "A comment" && memo.UID != "comment0001" {
				copies = append(copies, memo)
			}
		}
		require.Len(t, copies, 1)
		require.NotNil(t, copies[0].ParentUID)
		require.NotEqual(t, "parent00001", *copies[0].ParentUID, "the copied comment threads under the copied parent")
	})
}

func TestImportMemoExportRestoresCommentThread(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		policy                    apipb.ImportMemosRequest_ConflictPolicy
		selected                  []string
		importAsOther             bool
		created, updated, skipped int32
	}{
		{name: "duplicate", policy: apipb.ImportMemosRequest_DUPLICATE, created: 3},
		{name: "skip existing parent note", policy: apipb.ImportMemosRequest_SKIP, created: 2, skipped: 1},
		{name: "replace existing parent note", policy: apipb.ImportMemosRequest_REPLACE, created: 2, updated: 1},
		{name: "link an unselected parent note", policy: apipb.ImportMemosRequest_SKIP, selected: []string{"thread-comment", "thread-reply"}, created: 2},
		{name: "do not link another account's parent note", policy: apipb.ImportMemosRequest_SKIP, selected: []string{"thread-comment", "thread-reply"}, importAsOther: true, created: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ts := NewTestService(t)
			defer ts.Cleanup()
			ts.Profile.Personal = true
			ctx := context.Background()
			author, err := ts.CreateRegularUser(ctx, "thread-author")
			require.NoError(t, err)
			authorCtx := ts.CreateUserContext(ctx, author.ID)
			parent, err := ts.Service.CreateMemo(authorCtx, &apipb.CreateMemoRequest{
				MemoId: "thread-parent", Memo: &apipb.Memo{Content: "parent note"},
			})
			require.NoError(t, err)
			comment, err := ts.Service.CreateMemoComment(authorCtx, &apipb.CreateMemoCommentRequest{
				Parent: parent.Name, CommentId: "thread-comment", Comment: &apipb.Memo{Content: "thread comment"},
			})
			require.NoError(t, err)
			_, err = ts.Service.CreateMemoComment(authorCtx, &apipb.CreateMemoCommentRequest{
				Parent: comment.Name, CommentId: "thread-reply", Comment: &apipb.Memo{Content: "nested reply"},
			})
			require.NoError(t, err)
			var data bytes.Buffer
			require.NoError(t, ts.Service.WriteMemoExport(ctx, author, &data, time.Now(), tc.selected...))
			archive := readArchive(t, data.Bytes())
			importer := author
			originalUIDs := []string{"thread-parent", "thread-comment", "thread-reply"}
			if tc.importAsOther {
				importer, err = ts.CreateRegularUser(ctx, "other-importer")
				require.NoError(t, err)
			} else if tc.policy != apipb.ImportMemosRequest_DUPLICATE {
				// Keep the original parent to exercise restoration into an existing thread.
				for _, uid := range []string{"thread-reply", "thread-comment"} {
					old, err := ts.Store.GetMemo(ctx, &store.FindMemo{UID: &uid})
					require.NoError(t, err)
					require.NotNil(t, old)
					require.NoError(t, ts.Store.DeleteMemo(ctx, &store.DeleteMemo{ID: old.ID}))
				}
			}
			report, err := ts.Service.ImportMemoExport(ts.CreateUserContext(ctx, importer.ID), importer, archive, tc.policy)
			require.NoError(t, err)
			require.Zero(t, report.Failed, "%v", report.Failures)
			require.Equal(t, tc.created, report.Created)
			require.Equal(t, tc.updated, report.Updated)
			require.Equal(t, tc.skipped, report.Skipped)

			byContent := make(map[string]*store.Memo)
			memos, err := ts.Store.ListMemos(ctx, &store.FindMemo{CreatorID: &importer.ID})
			require.NoError(t, err)
			for _, memo := range memos {
				if tc.policy == apipb.ImportMemosRequest_DUPLICATE && slices.Contains(originalUIDs, memo.UID) {
					continue
				}
				byContent[memo.Content] = memo
			}
			restoredComment, restoredReply := byContent["thread comment"], byContent["nested reply"]
			require.NotNil(t, restoredComment)
			require.NotNil(t, restoredReply)
			require.Equal(t, &restoredComment.UID, restoredReply.ParentUID)
			if tc.importAsOther {
				require.Nil(t, restoredComment.ParentUID)
				require.Len(t, report.Warnings, 1)
			} else {
				restoredParent := byContent["parent note"]
				require.NotNil(t, restoredParent)
				require.Equal(t, &restoredParent.UID, restoredComment.ParentUID)
			}
		})
	}
}

func userName(user *store.User) string {
	return api.BuildUserName(user.Username)
}

func TestImportMemosExportFormats(t *testing.T) {
	for _, filename := range []string{"1.0/golden.zip", "1.0/legacy.zip", "1.1/golden.zip", "1.2/golden.zip"} {
		t.Run(filename, func(t *testing.T) {
			ts := NewTestService(t)
			defer ts.Cleanup()
			t.Cleanup(ts.Service.CloseUploads)
			user, err := ts.CreateRegularUser(context.Background(), "importer")
			require.NoError(t, err)
			ctx := ts.CreateUserContext(context.Background(), user.ID)
			data, err := os.ReadFile(filepath.Join("..", "..", "..", "core", "memoexport", "testdata", filename))
			require.NoError(t, err)
			response, err := ts.Service.ImportMemos(ctx, &apipb.ImportMemosRequest{
				Name:        userName(user),
				Upload:      &apipb.ImportMemosRequest_Spec{Spec: &apipb.ImportMemosSpec{TotalSize: int64(len(data))}},
				Data:        data,
				FinishWrite: true,
			})
			require.NoError(t, err)
			report := response.GetReport()
			require.NotNil(t, report)
			require.EqualValues(t, 3, report.Created)
			require.Empty(t, report.Failures)
			memos, err := ts.Store.ListMemos(ctx, &store.FindMemo{CreatorID: &user.ID})
			require.NoError(t, err)
			require.Len(t, memos, 3)
			// Every v1 fixture contains an archived reply on the same parent.
			comments, err := ts.Service.ListMemoComments(ctx, &apipb.ListMemoCommentsRequest{Parent: "memos/Xy7LmN01"})
			require.NoError(t, err)
			require.Len(t, comments.Comments, 1)
			require.Equal(t, "memos/Cm9Rt4v7", comments.Comments[0].Name)
			note, err := ts.Service.GetMemo(ctx, &apipb.GetMemoRequest{Name: "memos/Ab3kZ9q2"})
			require.NoError(t, err)
			if filename != "1.0/golden.zip" && filename != "1.0/legacy.zip" {
				require.Equal(t, "memos/Xy7LmN01", note.AnnotationOf)
			} else {
				require.Empty(t, note.AnnotationOf)
			}
		})
	}
}

func TestImportMemos(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()
	t.Cleanup(ts.Service.CloseUploads)
	fixture := buildArchiveFixture(t, ts, "owner")
	exported := exportArchiveBytes(t, ts, fixture.user)
	name := userName(fixture.user)
	importMemos := func(ctx context.Context, request *apipb.ImportMemosRequest) (*apipb.ImportMemosResponse, error) {
		request.Name = name
		return ts.Service.ImportMemos(ctx, request)
	}

	t.Run("one call stages, plans, then imports on a second finish", func(t *testing.T) {
		response, err := importMemos(fixture.userCtx, &apipb.ImportMemosRequest{
			Upload:       &apipb.ImportMemosRequest_Spec{Spec: &apipb.ImportMemosSpec{TotalSize: int64(len(exported))}},
			Data:         exported,
			FinishWrite:  true,
			ValidateOnly: true,
		})
		require.NoError(t, err)
		require.NotEmpty(t, response.UploadId)
		require.Equal(t, int64(len(exported)), response.CommittedSize)
		plan := response.GetPlan()
		require.NotNil(t, plan, "a validate-only finish returns the plan")
		require.Equal(t, "owner", plan.Exporter)
		require.Equal(t, int32(5), plan.MemoCount)
		require.Equal(t, int32(1), plan.AttachmentCount)
		require.Equal(t, int32(5), plan.Existing)
		require.NotNil(t, plan.ExportTime)

		response, err = importMemos(fixture.userCtx, &apipb.ImportMemosRequest{
			Upload:         &apipb.ImportMemosRequest_UploadId{UploadId: response.UploadId},
			WriteOffset:    int64(len(exported)),
			FinishWrite:    true,
			ConflictPolicy: apipb.ImportMemosRequest_SKIP,
		})
		require.NoError(t, err)
		report := response.GetReport()
		require.NotNil(t, report, "a finishing call without validate_only imports")
		require.Equal(t, int32(5), report.Skipped)

		// A later call for an imported upload returns the same report.
		again, err := importMemos(fixture.userCtx, &apipb.ImportMemosRequest{
			Upload:      &apipb.ImportMemosRequest_UploadId{UploadId: response.UploadId},
			WriteOffset: int64(len(exported)),
			FinishWrite: true,
		})
		require.NoError(t, err)
		require.Equal(t, int32(5), again.GetReport().Skipped)
	})

	t.Run("chunks arrive in order and import straight away", func(t *testing.T) {
		importer, err := ts.CreateRegularUser(context.Background(), "chunked")
		require.NoError(t, err)
		importerCtx := ts.CreateUserContext(context.Background(), importer.ID)
		half := len(exported) / 2
		first, err := ts.Service.ImportMemos(importerCtx, &apipb.ImportMemosRequest{
			Name:   userName(importer),
			Upload: &apipb.ImportMemosRequest_Spec{Spec: &apipb.ImportMemosSpec{TotalSize: int64(len(exported))}},
			Data:   exported[:half],
		})
		require.NoError(t, err)
		require.Nil(t, first.Result)
		require.Equal(t, int64(half), first.CommittedSize)
		second, err := ts.Service.ImportMemos(importerCtx, &apipb.ImportMemosRequest{
			Name:        userName(importer),
			Upload:      &apipb.ImportMemosRequest_UploadId{UploadId: first.UploadId},
			WriteOffset: int64(half),
			Data:        exported[half:],
			FinishWrite: true,
		})
		require.NoError(t, err)
		require.Equal(t, int32(5), second.GetReport().Created)
	})

	t.Run("rejects a file that is not an archive", func(t *testing.T) {
		garbage := []byte("not a zip")
		_, err := importMemos(fixture.userCtx, &apipb.ImportMemosRequest{
			Upload:      &apipb.ImportMemosRequest_Spec{Spec: &apipb.ImportMemosSpec{TotalSize: int64(len(garbage))}},
			Data:        garbage,
			FinishWrite: true,
		})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
		require.Contains(t, err.Error(), "invalid memo export file")
	})

	t.Run("refuses another account's upload id", func(t *testing.T) {
		response, err := importMemos(fixture.userCtx, &apipb.ImportMemosRequest{
			Upload: &apipb.ImportMemosRequest_Spec{Spec: &apipb.ImportMemosSpec{TotalSize: int64(len(exported))}},
		})
		require.NoError(t, err)
		other, err := ts.CreateRegularUser(context.Background(), "intruder")
		require.NoError(t, err)
		_, err = ts.Service.ImportMemos(ts.CreateUserContext(context.Background(), other.ID), &apipb.ImportMemosRequest{
			Name:   userName(other),
			Upload: &apipb.ImportMemosRequest_UploadId{UploadId: response.UploadId},
		})
		require.Equal(t, codes.NotFound, status.Code(err))
	})
}

func buildImportArchive(t *testing.T, username string, attachments []struct {
	uid, filename string
	content       []byte
}) []byte {
	t.Helper()
	return buildImportArchiveWithContent(t, username, "imported memo", attachments)
}

// buildImportArchiveWithContent writes an export file with the given content
// and attachments. Sizes and digests are computed from the attachment bytes.
func buildImportArchiveWithContent(t *testing.T, username, content string, attachments []struct {
	uid, filename string
	content       []byte
}) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer := memoexport.NewWriter(&buf, mustTime(t, "2026-04-01T00:00:00Z"))
	require.NoError(t, writer.WriteManifest(&memoexport.Manifest{
		Format: memoexport.Format, FormatVersion: memoexport.FormatVersion,
		Generator:  memoexport.Generator{Name: "test", Version: "1"},
		ExportTime: "2026-04-01T00:00:00Z",
		Scope:      memoexport.Scope{Kind: memoexport.ScopeKindUser, User: &memoexport.ScopeUser{Username: username}},
	}))
	record := &memoexport.Memo{
		UID: "importedmemo1", Creator: username, CreateTime: "2026-04-01T00:00:00Z", UpdateTime: "2026-04-01T00:00:00Z",
		State: "NORMAL", Visibility: "PRIVATE", ContentPath: memoexport.ContentPath("importedmemo1"),
	}
	for _, attachment := range attachments {
		path := memoexport.AttachmentPath(attachment.uid, attachment.filename)
		digest, size, err := writer.WriteAttachment(path, bytes.NewReader(attachment.content))
		require.NoError(t, err)
		record.Attachments = append(record.Attachments, memoexport.Attachment{
			UID: attachment.uid, Filename: attachment.filename, Type: "application/octet-stream", Size: size, SHA256: digest, Path: path,
			CreateTime: "2026-04-01T00:00:00Z",
		})
	}
	require.NoError(t, writer.WriteMemo(record, []byte(content)))
	require.NoError(t, writer.Close())
	return buf.Bytes()
}

// An invalid attachment filename fails its memo. Only attachments the failed
// import created are discarded.
func TestImportMemosFailureKeepsPreexistingAttachment(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()
	t.Cleanup(ts.Service.CloseUploads)
	ctx := context.Background()
	user, err := ts.CreateRegularUser(ctx, "keeper")
	require.NoError(t, err)
	userCtx := ts.CreateUserContext(ctx, user.ID)

	existingContent := []byte("bytes the user already uploaded")
	existing, err := ts.Service.CreateAttachment(userCtx, &apipb.CreateAttachmentRequest{
		AttachmentId: "keepme0001",
		Attachment:   &apipb.Attachment{Filename: "keep.bin", Type: "application/octet-stream", Content: existingContent},
	})
	require.NoError(t, err)

	archive := buildImportArchive(t, "keeper", []struct {
		uid, filename string
		content       []byte
	}{
		{"keepme0001", "keep.bin", existingContent},
		{"discard0001", "discard.bin", []byte("bytes written by this import")},
		{"invalid0001", ".bad.bin", []byte("bytes with an invalid filename")},
	})
	response, err := ts.Service.ImportMemos(userCtx, &apipb.ImportMemosRequest{
		Name:        userName(user),
		Upload:      &apipb.ImportMemosRequest_Spec{Spec: &apipb.ImportMemosSpec{TotalSize: int64(len(archive))}},
		Data:        archive,
		FinishWrite: true,
	})
	require.NoError(t, err)
	report := response.GetReport()
	require.NotNil(t, report)
	require.Equal(t, int32(1), report.Failed)
	require.Zero(t, report.Created)

	kept, err := ts.Service.GetAttachment(userCtx, &apipb.GetAttachmentRequest{Name: existing.Name})
	require.NoError(t, err, "the pre-existing attachment survives the failed import")
	require.Equal(t, existing.Name, kept.Name)

	_, err = ts.Service.GetAttachment(userCtx, &apipb.GetAttachmentRequest{Name: "attachments/discard0001"})
	require.Equal(t, codes.NotFound, status.Code(err), "the import's new attachment is discarded")
}

func TestReplaceImportedMemoValidatesIncomingImageReferences(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()
	ctx := context.Background()
	user, err := ts.CreateRegularUser(ctx, "replace-image-owner")
	require.NoError(t, err)
	userCtx := ts.CreateUserContext(ctx, user.ID)
	memo, err := ts.Service.CreateMemo(userCtx, &apipb.CreateMemoRequest{
		MemoId: "importedmemo1",
		Memo:   &apipb.Memo{Content: "original"},
	})
	require.NoError(t, err)
	existingContent := []byte("bytes the user already uploaded")
	existing, err := ts.Service.CreateAttachment(userCtx, &apipb.CreateAttachmentRequest{
		AttachmentId: "keepme0001",
		Attachment:   &apipb.Attachment{Filename: "keep.bin", Type: "application/octet-stream", Content: existingContent},
	})
	require.NoError(t, err)

	data := buildImportArchiveWithContent(t, user.Username, "![missing](/file/attachments/missingimage)", []struct {
		uid, filename string
		content       []byte
	}{
		{"keepme0001", "keep.bin", existingContent},
		{"discard0001", "discard.bin", []byte("bytes written by this import")},
	})
	report, err := ts.Service.ImportMemoExport(userCtx, user, readArchive(t, data), apipb.ImportMemosRequest_REPLACE)
	require.NoError(t, err)
	require.Zero(t, report.Updated)
	require.EqualValues(t, 1, report.Failed)
	require.Contains(t, report.Failures[0].Message, "missingimage")
	unchanged, err := ts.Service.GetMemo(userCtx, &apipb.GetMemoRequest{Name: memo.Name})
	require.NoError(t, err)
	require.Equal(t, "original", unchanged.Content)
	require.Empty(t, unchanged.Attachments)
	_, err = ts.Service.GetAttachment(userCtx, &apipb.GetAttachmentRequest{Name: existing.Name})
	require.NoError(t, err)
	_, err = ts.Service.GetAttachment(userCtx, &apipb.GetAttachmentRequest{Name: "attachments/discard0001"})
	require.Equal(t, codes.NotFound, status.Code(err))
}

// Imported memos and stored attachments count against the same per-user
// write and upload budgets as the regular create paths.
func TestImportMemosChargesWriteAndUploadBudgets(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()
	t.Cleanup(ts.Service.CloseUploads)
	limiter := ratelimit.NewMemoryLimiter(ratelimit.DefaultPolicy())
	ts.Service.RateLimiter = limiter
	ctx := context.Background()
	user, err := ts.CreateRegularUser(ctx, "charged")
	require.NoError(t, err)
	userCtx := ts.CreateUserContext(ctx, user.ID)
	key := strconv.Itoa(int(user.ID))
	writeBefore := limiter.Allowed(ratelimit.ScopeWriteUser, key, 1).Remaining
	uploadBefore := limiter.Allowed(ratelimit.ScopeUploadUser, key, 1).Remaining

	archive := buildImportArchive(t, "charged", []struct {
		uid, filename string
		content       []byte
	}{{"newfile001", "new.bin", []byte("fresh bytes")}})
	response, err := ts.Service.ImportMemos(userCtx, &apipb.ImportMemosRequest{
		Name:        userName(user),
		Upload:      &apipb.ImportMemosRequest_Spec{Spec: &apipb.ImportMemosSpec{TotalSize: int64(len(archive))}},
		Data:        archive,
		FinishWrite: true,
	})
	require.NoError(t, err)
	require.Equal(t, int32(1), response.GetReport().Created)

	require.Equal(t, writeBefore-1, limiter.Allowed(ratelimit.ScopeWriteUser, key, 1).Remaining)
	require.Equal(t, uploadBefore-1, limiter.Allowed(ratelimit.ScopeUploadUser, key, 1).Remaining)
}
