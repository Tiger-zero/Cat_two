package api

import (
	"context"
	stderrors "errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/pkg/errors"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	apipb "github.com/usememos/memos/proto/gen/api"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

var (
	errMemoCreatorNotFound     = stderrors.New("memo creator not found")
	errReactionCreatorNotFound = stderrors.New("reaction creator not found")
)

// MemoRevision identifies one writable state of a memo. Its row identity
// prevents a revision from matching a different memo that later reuses a UID.
func MemoRevision(memo *store.Memo) string {
	return fmt.Sprintf("%d:%d", memo.ID, memo.Revision)
}

func (s *APIService) convertMemoFromStore(ctx context.Context, memo *store.Memo, reactions []*store.Reaction, attachments []*store.Attachment, relations []*apipb.MemoRelation) (*apipb.Memo, error) {
	creatorMap, err := s.listUsersByID(ctx, []int32{memo.CreatorID})
	if err != nil {
		return nil, errors.Wrap(err, "failed to list memo creators")
	}
	return s.convertMemoFromStoreWithCreators(ctx, memo, reactions, attachments, relations, creatorMap)
}

func (s *APIService) convertMemoFromStoreWithCreators(ctx context.Context, memo *store.Memo, reactions []*store.Reaction, attachments []*store.Attachment, relations []*apipb.MemoRelation, creatorMap map[int32]*store.User) (*apipb.Memo, error) {
	name := buildMemoName(memo.UID)
	creator := creatorMap[memo.CreatorID]
	if creator == nil {
		return nil, errMemoCreatorNotFound
	}
	channel := memo.Payload.GetCreationChannel()
	if channel == "" {
		channel = store.MemoCreationChannelUnknown
	}
	memoMessage := &apipb.Memo{
		CreationChannel: channel,
		AnnotationCount: memo.AnnotationCount,
		Name:            name,
		Creator:         BuildUserName(creator.Username),
		CreateTime:      timestamppb.New(time.Unix(memo.CreatedTs, 0)),
		UpdateTime:      timestamppb.New(time.Unix(memo.UpdatedTs, 0)),
		Content:         memo.Content,
		Visibility:      apipb.Visibility_PRIVATE,
		Pinned:          memo.Pinned,
		Revision:        MemoRevision(memo),
	}
	if memo.Payload != nil {
		memoMessage.Tags = memo.Payload.Tags
		memoMessage.Property = convertMemoPropertyFromStore(memo.Payload.Property)
		memoMessage.Location = convertLocationFromStore(memo.Payload.Location)
	}

	// A legacy comment can belong to a different author from its parent.
	// Project the parent only when the same author can read both notes.
	if memo.ParentUID != nil {
		parent, err := s.Store.GetMemo(ctx, &store.FindMemo{
			UID: memo.ParentUID, Access: &store.MemoAccessScope{UserID: &memo.CreatorID}, ExcludeContent: true,
		})
		if err != nil {
			return nil, errors.Wrap(err, "failed to resolve comment parent")
		}
		if parent != nil {
			parentName := buildMemoName(parent.UID)
			memoMessage.Parent = &parentName
		}
	}

	// Reactions have no independent audience and are readable whenever this
	// memo is readable. Conversion is reached only after memo authorization.
	reactionMessages, err := s.convertReactionsFromStoreWithCreators(ctx, reactions, creatorMap, name)
	if err != nil {
		return nil, errors.Wrap(err, "failed to convert reactions")
	}
	memoMessage.Reactions = reactionMessages

	if relations != nil {
		memoMessage.Relations = relations
		for _, rel := range relations {
			if rel.Type == apipb.MemoRelation_ANNOTATION && rel.GetMemo().GetName() == name {
				memoMessage.AnnotationOf = rel.GetRelatedMemo().GetName()
				break
			}
		}
	} else {
		memoMessage.Relations = []*apipb.MemoRelation{}
	}

	memoMessage.Attachments = []*apipb.Attachment{}
	for _, attachment := range attachments {
		attachmentResponse := convertAttachmentFromStore(attachment)
		memoMessage.Attachments = append(memoMessage.Attachments, attachmentResponse)
	}

	snippet, err := s.getMemoContentSnippet(memo.Content)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get memo content snippet")
	}
	memoMessage.Snippet = snippet

	return memoMessage, nil
}

func (s *APIService) listUsersByIDWithExisting(ctx context.Context, userIDs []int32, existing map[int32]*store.User) (map[int32]*store.User, error) {
	usersByID := make(map[int32]*store.User, len(existing)+len(userIDs))
	for userID, user := range existing {
		if user != nil {
			usersByID[userID] = user
		}
	}

	missingUserIDs := make([]int32, 0, len(userIDs))
	seenMissingUserIDs := make(map[int32]struct{}, len(userIDs))
	for _, userID := range userIDs {
		if _, ok := usersByID[userID]; ok {
			continue
		}
		if _, ok := seenMissingUserIDs[userID]; ok {
			continue
		}
		seenMissingUserIDs[userID] = struct{}{}
		missingUserIDs = append(missingUserIDs, userID)
	}

	if len(missingUserIDs) == 0 {
		return usersByID, nil
	}

	missingUsersByID, err := s.listUsersByID(ctx, missingUserIDs)
	if err != nil {
		return nil, err
	}
	for userID, user := range missingUsersByID {
		if user != nil {
			usersByID[userID] = user
		}
	}
	return usersByID, nil
}

func (s *APIService) convertReactionsFromStoreWithCreators(ctx context.Context, reactions []*store.Reaction, creatorMap map[int32]*store.User, memoName string) ([]*apipb.Reaction, error) {
	if len(reactions) == 0 {
		return []*apipb.Reaction{}, nil
	}

	creatorIDs := make([]int32, 0, len(reactions))
	for _, reaction := range reactions {
		creatorIDs = append(creatorIDs, reaction.CreatorID)
	}
	creatorsByID, err := s.listUsersByIDWithExisting(ctx, creatorIDs, creatorMap)
	if err != nil {
		return nil, err
	}

	reactionMessages := make([]*apipb.Reaction, 0, len(reactions))
	for _, reaction := range reactions {
		reactionMessage, err := convertReactionFromStoreWithCreators(reaction, creatorsByID, memoName)
		if err != nil {
			if stderrors.Is(err, errReactionCreatorNotFound) {
				slog.Warn("Skipping reaction with missing creator",
					slog.Int64("reaction_id", int64(reaction.ID)),
					slog.Int64("creator_id", int64(reaction.CreatorID)),
					slog.Int64("memo_id", int64(reaction.MemoID)),
				)
				continue
			}
			return nil, err
		}
		reactionMessages = append(reactionMessages, reactionMessage)
	}
	return reactionMessages, nil
}

func convertReactionFromStoreWithCreators(reaction *store.Reaction, creatorsByID map[int32]*store.User, memoName string) (*apipb.Reaction, error) {
	creator := creatorsByID[reaction.CreatorID]
	if creator == nil {
		return nil, errReactionCreatorNotFound
	}

	reactionUID := fmt.Sprintf("%d", reaction.ID)
	return &apipb.Reaction{
		Name:         fmt.Sprintf("%s/%s%s", memoName, ReactionNamePrefix, reactionUID),
		Creator:      BuildUserName(creator.Username),
		ReactionType: reaction.ReactionType,
		CreateTime:   timestamppb.New(time.Unix(reaction.CreatedTs, 0)),
	}, nil
}

type memoRelationView int

const (
	memoListRelations memoRelationView = iota
	memoDetailRelations
	explicitMemoRelations
)

// batchConvertMemoRelations batch-loads relations for a list of memos and returns
// a map from memo ID to its converted relations. This avoids N+1 queries when listing memos.
func (s *APIService) batchConvertMemoRelations(ctx context.Context, memos []*store.Memo, view memoRelationView) (map[int32][]*apipb.MemoRelation, error) {
	if len(memos) == 0 {
		return map[int32][]*apipb.MemoRelation{}, nil
	}

	accessScope, _, err := s.resolveMemoAccessScope(ctx)
	if err != nil {
		return nil, err
	}

	memoIDs := make([]int32, len(memos))
	for i, m := range memos {
		memoIDs[i] = m.ID
	}

	outgoingRelations, err := s.Store.ListMemoRelations(ctx, &store.FindMemoRelation{
		SourceMemoIDList: memoIDs,
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to batch list outgoing memo relations")
	}
	incomingRelations, err := s.Store.ListMemoRelations(ctx, &store.FindMemoRelation{
		RelatedMemoIDList: memoIDs, ExcludeAnnotations: true,
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to batch list incoming memo relations")
	}
	relations := mergeMemoRelations(outgoingRelations, incomingRelations)
	return s.projectMemoRelations(ctx, memos, relations, accessScope, view)
}

func (s *APIService) projectMemoRelations(ctx context.Context, memos []*store.Memo, relations []*store.MemoRelation, accessScope *store.MemoAccessScope, view memoRelationView) (map[int32][]*apipb.MemoRelation, error) {
	memoIDSet := make(map[int32]bool, len(memos))
	for _, m := range memos {
		memoIDSet[m.ID] = true
	}

	// List pages only need the original notes' snippets for annotation cards.
	// Load other off-page endpoints as metadata, without opening their Markdown files.
	needed := make(map[int32]bool)
	for _, r := range relations {
		needed[r.MemoID] = needed[r.MemoID] || view != memoListRelations
		needed[r.RelatedMemoID] = needed[r.RelatedMemoID] || view != memoListRelations || r.Type == store.MemoRelationAnnotation
	}
	byID := make(map[int32]*store.Memo, len(needed))
	for _, m := range memos {
		byID[m.ID] = m
	}
	var metadataIDs, contentIDs []int32
	for id, snippet := range needed {
		if byID[id] != nil {
			continue
		}
		if snippet {
			contentIDs = append(contentIDs, id)
		} else {
			metadataIDs = append(metadataIDs, id)
		}
	}
	for _, find := range []store.FindMemo{
		{IDList: metadataIDs, Access: accessScope, ExcludeContent: true},
		{IDList: contentIDs, Access: accessScope, ExcludeContent: view == memoListRelations, IncludeContentPreview: view == memoListRelations},
	} {
		if len(find.IDList) == 0 {
			continue
		}
		related, err := s.Store.ListMemos(ctx, &find)
		if err != nil {
			return nil, errors.Wrap(err, "failed to batch fetch related memos")
		}
		for _, m := range related {
			byID[m.ID] = m
		}
	}
	snippets := make(map[int32]string)
	for id, snippet := range needed {
		if m := byID[id]; m != nil && snippet {
			content := m.Content
			if view == memoListRelations && !memoIDSet[id] {
				content = m.ContentPreview
			}
			text, err := s.getMemoContentSnippet(content)
			if err != nil {
				return nil, errors.Wrap(err, "failed to get related memo content snippet")
			}
			snippets[id] = text
		}
	}

	// Build the result map: memo ID → its relations (both directions).
	result := make(map[int32][]*apipb.MemoRelation, len(memos))
	for _, r := range relations {
		from, to := byID[r.MemoID], byID[r.RelatedMemoID]
		if from == nil || to == nil {
			continue
		}
		relation := &apipb.MemoRelation{
			Memo:        &apipb.MemoRelation_MemoRef{Name: buildMemoName(from.UID)},
			RelatedMemo: &apipb.MemoRelation_MemoRef{Name: buildMemoName(to.UID)},
			Type:        convertMemoRelationTypeFromStore(r.Type),
		}
		if view != memoListRelations {
			relation.Memo.Snippet = snippets[from.ID]
			relation.RelatedMemo.Snippet = snippets[to.ID]
		}
		if r.Type == store.MemoRelationAnnotation {
			relation.RelatedMemo.Snippet = snippets[to.ID]
			relation.RelatedMemo.CreateTime = timestamppb.New(time.Unix(to.CreatedTs, 0))
			relation.RelatedMemo.Tags = to.Payload.GetTags()
		}

		// Add to the memo that owns this relation (both directions).
		if memoIDSet[r.MemoID] {
			result[r.MemoID] = append(result[r.MemoID], relation)
		}
		if memoIDSet[r.RelatedMemoID] && (r.Type != store.MemoRelationAnnotation || view == explicitMemoRelations) {
			result[r.RelatedMemoID] = append(result[r.RelatedMemoID], relation)
		}
	}

	return result, nil
}

// loadMemoRelations loads relations for a single memo and converts them to API format.
func (s *APIService) loadMemoRelations(ctx context.Context, memo *store.Memo) ([]*apipb.MemoRelation, error) {
	relationMap, err := s.batchConvertMemoRelations(ctx, []*store.Memo{memo}, memoDetailRelations)
	if err != nil {
		return nil, err
	}
	return relationMap[memo.ID], nil
}

func mergeMemoRelations(groups ...[]*store.MemoRelation) []*store.MemoRelation {
	seen := make(map[string]struct{})
	merged := make([]*store.MemoRelation, 0)
	for _, relations := range groups {
		for _, relation := range relations {
			key := fmt.Sprintf("%d:%d:%s", relation.MemoID, relation.RelatedMemoID, relation.Type)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			merged = append(merged, relation)
		}
	}
	return merged
}

func convertMemoPropertyFromStore(property *storepb.MemoPayload_Property) *apipb.Memo_Property {
	if property == nil {
		return nil
	}
	return &apipb.Memo_Property{
		HasLink:            property.HasLink,
		HasTaskList:        property.HasTaskList,
		HasCode:            property.HasCode,
		HasIncompleteTasks: property.HasIncompleteTasks,
		HasInlineImage:     property.HasInlineImage,
		Title:              property.Title,
	}
}

func convertLocationFromStore(location *storepb.MemoPayload_Location) *apipb.Location {
	if location == nil {
		return nil
	}
	return &apipb.Location{
		Placeholder: location.Placeholder,
		Latitude:    location.Latitude,
		Longitude:   location.Longitude,
	}
}

func validateCreateMemoVisibility(visibility apipb.Visibility) (store.Visibility, error) {
	switch visibility {
	case apipb.Visibility_VISIBILITY_UNSPECIFIED, apipb.Visibility_PRIVATE, apipb.Visibility_PROTECTED, apipb.Visibility_PUBLIC:
		return store.Private, nil
	default:
		return "", status.Errorf(codes.InvalidArgument, "invalid memo visibility")
	}
}

func validateUpdateMemoVisibility(visibility apipb.Visibility) (store.Visibility, error) {
	if visibility == apipb.Visibility_VISIBILITY_UNSPECIFIED {
		return "", status.Errorf(codes.InvalidArgument, "visibility must be specified")
	}
	return validateCreateMemoVisibility(visibility)
}

func (s *APIService) getMemoContentSnippet(content string) (string, error) {
	// Use goldmark service for snippet generation
	snippet, err := s.MarkdownService.GenerateSnippet([]byte(content), 64)
	if err != nil {
		return "", errors.Wrap(err, "failed to generate snippet")
	}
	return snippet, nil
}
