package sqlite

import (
	"context"
	"database/sql"
	stderrors "errors"
	"slices"
	"time"

	"github.com/usememos/memos/store"
)

type sqliteRelationMemoState struct {
	id         int32
	uid        string
	creatorID  int32
	visibility store.Visibility
	revision   int64
}

func validateSQLiteMemoRelationEndpoints(ctx context.Context, executor dbExecutor, mutation *store.MemoMutation) error {
	if !mutation.ReplaceReferenceRelations && mutation.CommentContextMemoID == nil && mutation.AnnotationTargetID == nil {
		return nil
	}

	actorUserID := mutation.ActorUserID()
	actor, err := readSQLiteMemoActor(ctx, executor, actorUserID)
	if err != nil {
		return err
	}

	endpointIDs := sqliteRelationAuthorizationEndpointIDs(mutation)
	for _, endpointID := range endpointIDs {
		isAnnotationTarget := mutation.AnnotationTargetID != nil && endpointID == *mutation.AnnotationTargetID
		state, err := getSQLiteRelationMemoState(ctx, executor, endpointID, isAnnotationTarget)
		if err != nil {
			if stderrors.Is(err, sql.ErrNoRows) {
				return store.ErrMemoMutationConflict
			}
			return err
		}
		snapshot := &store.MemoRelationEndpointSnapshot{
			ActorUserID:        actorUserID,
			Actor:              actor,
			EndpointID:         state.id,
			EndpointCreatorID:  state.creatorID,
			EndpointVisibility: state.visibility,
		}
		if err := store.ValidateMemoRelationEndpointRead(snapshot); err != nil {
			return err
		}
		if expected := mutation.AnnotationTargetRevision; isAnnotationTarget && expected != nil && state.revision != *expected {
			return store.ErrMemoRevisionConflict
		}
		if isAnnotationTarget && mutation.ReviewDay != "" {
			if err := validateReviewTarget(ctx, executor, mutation, state.uid); err != nil {
				return err
			}
		}
	}
	return nil
}

// Use the same locked visibility check as reading a review. A nil candidate
// list cannot create a new batch and state zero cannot advance progress.
func validateReviewTarget(ctx context.Context, tx dbExecutor, mutation *store.MemoMutation, uid string) error {
	now := time.Now()
	today := store.ReviewMidnight(now)
	if mutation.ReviewDay != today.Format(time.DateOnly) {
		return store.ErrMemoContextUnavailable
	}
	batch, err := applyReview(ctx, tx, &store.ReviewMutation{UserID: mutation.MemoCreatorID, Today: today, NowTs: now.Unix()})
	if stderrors.Is(err, store.ErrReviewPrivacy) {
		return store.ErrMemoPermissionDenied
	}
	if err != nil {
		return err
	}
	if batch == nil || !slices.ContainsFunc(batch.Items, func(entry store.ReviewEntry) bool { return entry.UID == uid }) {
		return store.ErrMemoContextUnavailable
	}
	return nil
}

func getSQLiteRelationMemoState(ctx context.Context, executor dbExecutor, memoID int32, topLevelOnly bool) (*sqliteRelationMemoState, error) {
	state := &sqliteRelationMemoState{}
	query := `SELECT id, uid, creator_id, visibility, revision FROM memo WHERE id = ? AND deleted_ts IS NULL`
	if topLevelOnly {
		query += " AND " + topLevelMemoPredicate
	}
	if err := executor.QueryRowContext(ctx, query, memoID).Scan(
		&state.id, &state.uid, &state.creatorID, &state.visibility, &state.revision,
	); err != nil {
		return nil, err
	}
	return state, nil
}

func sqliteRelationAuthorizationEndpointIDs(mutation *store.MemoMutation) []int32 {
	unique := make(map[int32]struct{}, len(mutation.ReferenceRelations)+1)
	if mutation.MemoCreate == nil && mutation.MemoID > 0 {
		unique[mutation.MemoID] = struct{}{}
	} else if mutation.CommentContextMemoID != nil {
		unique[*mutation.CommentContextMemoID] = struct{}{}
	} else if mutation.AnnotationTargetID != nil {
		unique[*mutation.AnnotationTargetID] = struct{}{}
	}
	for _, relation := range mutation.ReferenceRelations {
		if relation != nil {
			unique[relation.RelatedMemoID] = struct{}{}
		}
	}
	ids := make([]int32, 0, len(unique))
	for id := range unique {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}
