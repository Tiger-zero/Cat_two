package api

import (
	"context"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/usememos/memos/core/memoexport"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

// archiveQueryChunk bounds the number of IDs placed in one IN clause.
const archiveQueryChunk = 500

// memoExportData gathers everything one user's archive needs before any
// entry is written, so the manifest can carry accurate counts.
type memoExportData struct {
	memos                []*store.Memo
	attachmentsByID      map[int32][]*store.Attachment
	relatedIDsByID       map[int32][]int32
	annotationSourceByID map[int32]int32
	reactionsByID        map[int32][]*store.Reaction
	memoUIDs             map[int32]string
	ownedMemoUIDs        map[string]struct{}
	usernames            map[int32]string
	attachmentsCount     int
	records              map[int32]*memoexport.Memo
}

// WriteMemoExport writes the user's selected memos and their attachments. With
// no selection it exports all of the user's notes and comments outside the trash.
// Only one batch of Markdown bodies is hydrated at a time.
func (s *APIService) WriteMemoExport(ctx context.Context, user *store.User, w io.Writer, exportTime time.Time, memoUIDs ...string) error {
	export, manifest, err := s.prepareMemoExport(ctx, user, exportTime, memoUIDs)
	if err != nil {
		return err
	}
	writer := memoexport.NewWriter(w, exportTime)
	if err := writer.WriteManifest(manifest); err != nil {
		return err
	}
	for batch := range slices.Chunk(export.memos, 100) {
		ids := make([]int32, 0, len(batch))
		for _, memo := range batch {
			ids = append(ids, memo.ID)
		}
		loaded, err := s.Store.ListMemos(ctx, &store.FindMemo{CreatorID: &user.ID, IDList: ids})
		if err != nil {
			return err
		}
		bodies := make(map[int32]*store.Memo, len(loaded))
		for _, m := range loaded {
			bodies[m.ID] = m
		}
		for _, memo := range batch {
			body := bodies[memo.ID]
			if body == nil || body.Revision != memo.Revision {
				return errors.New("a selected memo changed during export")
			}
			record := export.records[memo.ID]
			for index, attachment := range export.attachmentsByID[memo.ID] {
				entry := &record.Attachments[index]
				if entry.Path == "" {
					continue
				}
				content, err := s.openAttachmentContent(ctx, attachment)
				if err != nil {
					return err
				}
				digest, size, err := writer.WriteAttachment(entry.Path, io.LimitReader(content, entry.Size+1))
				_ = content.Close()
				if err != nil {
					return err
				}
				if size != entry.Size {
					return errors.Errorf("attachment %s changed size during export", entry.UID)
				}
				entry.SHA256 = digest
			}
			if err := writer.WriteMemo(record, []byte(body.Content)); err != nil {
				return err
			}
		}
	}
	return writer.Close()
}

// CheckMemoExportCapacity runs the same limits as the actual download without
// opening any Markdown or attachment files.
func (s *APIService) CheckMemoExportCapacity(ctx context.Context, user *store.User, memoUIDs ...string) error {
	_, _, err := s.prepareMemoExport(ctx, user, time.Now(), memoUIDs)
	return err
}

func (s *APIService) prepareMemoExport(ctx context.Context, user *store.User, exportTime time.Time, uids []string) (*memoExportData, *memoexport.Manifest, error) {
	if user == nil {
		return nil, nil, errors.New("user is required")
	}
	export, err := s.loadMemoExportData(ctx, user, uids)
	if err != nil {
		return nil, nil, err
	}
	manifest := &memoexport.Manifest{
		Generator:  memoexport.Generator{Name: "memos", Version: s.Profile.Version},
		ExportTime: memoexport.FormatTime(exportTime.Unix()),
		Scope:      memoexport.Scope{Kind: memoexport.ScopeKindUser, User: &memoexport.ScopeUser{Username: user.Username, DisplayName: user.Nickname}},
		Counts:     &memoexport.Counts{Memos: len(export.memos), Attachments: export.attachmentsCount},
	}
	var budget memoexport.Capacity
	if err := budget.AddManifest(manifest); err != nil {
		return nil, nil, err
	}
	export.records = make(map[int32]*memoexport.Memo, len(export.memos))
	for _, memo := range export.memos {
		record, err := buildMemoExportRecord(user, export, memo)
		if err != nil {
			return nil, nil, err
		}
		if err := budget.AddMemo(record, memo.ContentSizeBytes); err != nil {
			return nil, nil, err
		}
		export.records[memo.ID] = record
	}
	return export, manifest, nil
}

func (s *APIService) loadMemoExportData(ctx context.Context, user *store.User, memoUIDs []string) (*memoExportData, error) {
	memos, err := s.Store.ListMemos(ctx, &store.FindMemo{CreatorID: &user.ID, UIDList: memoUIDs, ExcludeContent: true, IncludeContentSize: true})
	if err != nil {
		return nil, errors.Wrap(err, "failed to list memos")
	}
	export := &memoExportData{
		memos:                memos,
		attachmentsByID:      make(map[int32][]*store.Attachment),
		relatedIDsByID:       make(map[int32][]int32),
		annotationSourceByID: make(map[int32]int32),
		reactionsByID:        make(map[int32][]*store.Reaction),
		memoUIDs:             make(map[int32]string),
		ownedMemoUIDs:        make(map[string]struct{}, len(memos)),
		usernames:            map[int32]string{user.ID: user.Username},
	}
	memoIDs := make([]int32, 0, len(memos))
	for _, memo := range memos {
		memoIDs = append(memoIDs, memo.ID)
		export.memoUIDs[memo.ID] = memo.UID
		export.ownedMemoUIDs[memo.UID] = struct{}{}
	}

	unselectedRelatedMemoIDs := make(map[int32]struct{})
	reactorIDs := make(map[int32]struct{})
	for chunk := range slices.Chunk(memoIDs, archiveQueryChunk) {
		attachments, err := s.Store.ListAttachments(ctx, &store.FindAttachment{MemoIDList: chunk})
		if err != nil {
			return nil, errors.Wrap(err, "failed to list attachments")
		}
		for _, attachment := range attachments {
			if attachment.MemoID == nil {
				continue
			}
			export.attachmentsByID[*attachment.MemoID] = append(export.attachmentsByID[*attachment.MemoID], attachment)
			if attachment.StorageType != storepb.AttachmentStorageType_EXTERNAL {
				export.attachmentsCount++
			}
		}

		relations, err := s.Store.ListMemoRelations(ctx, &store.FindMemoRelation{SourceMemoIDList: chunk})
		if err != nil {
			return nil, errors.Wrap(err, "failed to list memo relations")
		}
		for _, relation := range relations {
			switch relation.Type {
			case store.MemoRelationReference:
				export.relatedIDsByID[relation.MemoID] = append(export.relatedIDsByID[relation.MemoID], relation.RelatedMemoID)
			case store.MemoRelationAnnotation:
				export.annotationSourceByID[relation.MemoID] = relation.RelatedMemoID
			default:
				continue
			}
			if _, own := export.memoUIDs[relation.RelatedMemoID]; !own {
				unselectedRelatedMemoIDs[relation.RelatedMemoID] = struct{}{}
			}
		}

		reactions, err := s.Store.ListReactions(ctx, &store.FindReaction{MemoIDList: chunk})
		if err != nil {
			return nil, errors.Wrap(err, "failed to list reactions")
		}
		for _, reaction := range reactions {
			export.reactionsByID[reaction.MemoID] = append(export.reactionsByID[reaction.MemoID], reaction)
			if reaction.CreatorID != user.ID {
				reactorIDs[reaction.CreatorID] = struct{}{}
			}
		}
	}

	for chunk := range slices.Chunk(slices.Sorted(maps.Keys(unselectedRelatedMemoIDs)), archiveQueryChunk) {
		related, err := s.Store.ListMemos(ctx, &store.FindMemo{IDList: chunk, CreatorID: &user.ID, ExcludeContent: true})
		if err != nil {
			return nil, errors.Wrap(err, "failed to list related memos")
		}
		for _, memo := range related {
			export.memoUIDs[memo.ID] = memo.UID
			export.ownedMemoUIDs[memo.UID] = struct{}{}
		}
	}
	unselectedParentUIDs := make(map[string]struct{})
	for _, memo := range export.memos {
		if memo.ParentUID == nil || *memo.ParentUID == "" {
			continue
		}
		if _, owned := export.ownedMemoUIDs[*memo.ParentUID]; !owned {
			unselectedParentUIDs[*memo.ParentUID] = struct{}{}
		}
	}
	for chunk := range slices.Chunk(slices.Sorted(maps.Keys(unselectedParentUIDs)), archiveQueryChunk) {
		parents, err := s.Store.ListMemos(ctx, &store.FindMemo{UIDList: chunk, CreatorID: &user.ID, ExcludeContent: true})
		if err != nil {
			return nil, errors.Wrap(err, "failed to list parent memos")
		}
		for _, memo := range parents {
			export.ownedMemoUIDs[memo.UID] = struct{}{}
		}
	}
	for chunk := range slices.Chunk(slices.Sorted(maps.Keys(reactorIDs)), archiveQueryChunk) {
		users, err := s.Store.ListUsers(ctx, &store.FindUser{IDList: chunk})
		if err != nil {
			return nil, errors.Wrap(err, "failed to list users")
		}
		for _, reactor := range users {
			export.usernames[reactor.ID] = reactor.Username
		}
	}
	return export, nil
}

func buildMemoExportRecord(user *store.User, export *memoExportData, memo *store.Memo) (*memoexport.Memo, error) {
	record := &memoexport.Memo{
		CreationChannel: memo.Payload.GetCreationChannel(),
		UID:             memo.UID,
		ContentPath:     memoexport.ContentPath(memo.UID),
		Creator:         user.Username,
		CreateTime:      memoexport.FormatTime(memo.CreatedTs),
		UpdateTime:      memoexport.FormatTime(memo.UpdatedTs),
		State:           "NORMAL", // Required by the version 1 ZIP format.
		Visibility:      store.Private.String(),
		Pinned:          memo.Pinned,
		Tags:            memo.Payload.GetTags(),
		AnnotationOf:    export.memoUIDs[export.annotationSourceByID[memo.ID]],
	}
	if location := memo.Payload.GetLocation(); location != nil {
		record.Location = &memoexport.Location{
			Placeholder: location.Placeholder,
			Latitude:    location.Latitude,
			Longitude:   location.Longitude,
		}
	}
	if memo.ParentUID != nil {
		if _, owned := export.ownedMemoUIDs[*memo.ParentUID]; owned {
			record.Parent = *memo.ParentUID
		}
	}
	for _, relatedID := range export.relatedIDsByID[memo.ID] {
		uid, ok := export.memoUIDs[relatedID]
		if !ok {
			continue
		}
		record.Relations = append(record.Relations, memoexport.Relation{Type: memoexport.RelationReference, Memo: uid})
	}
	for _, reaction := range export.reactionsByID[memo.ID] {
		username, ok := export.usernames[reaction.CreatorID]
		if !ok {
			continue
		}
		record.Reactions = append(record.Reactions, memoexport.Reaction{
			ReactionType: reaction.ReactionType,
			Creator:      username,
			CreateTime:   memoexport.FormatTime(reaction.CreatedTs),
		})
	}
	for _, attachment := range export.attachmentsByID[memo.ID] {
		entry := memoexport.Attachment{
			UID:        attachment.UID,
			Filename:   attachment.Filename,
			Type:       attachment.Type,
			Size:       attachment.Size,
			CreateTime: memoexport.FormatTime(attachment.CreatedTs),
		}
		if metadata := convertMediaMetadataFromStore(attachment.Payload.GetMediaMetadata()); metadata != nil {
			raw, err := protojson.Marshal(metadata)
			if err != nil {
				return nil, errors.Wrapf(err, "failed to encode media metadata of attachment %s", attachment.UID)
			}
			entry.MediaMetadata = raw
		}
		if motion := convertMotionMediaFromStore(getAttachmentMotionMedia(attachment)); motion != nil {
			raw, err := protojson.Marshal(motion)
			if err != nil {
				return nil, errors.Wrapf(err, "failed to encode motion metadata of attachment %s", attachment.UID)
			}
			entry.MotionMedia = raw
		}
		if attachment.StorageType == storepb.AttachmentStorageType_EXTERNAL {
			entry.ExternalLink = attachment.Reference
		} else {
			entry.Path = memoexport.AttachmentPath(attachment.UID, attachment.Filename)
			entry.SHA256 = strings.Repeat("0", 64) // fixed wire size; filled from the file during download.
		}
		record.Attachments = append(record.Attachments, entry)
	}
	return record, nil
}
