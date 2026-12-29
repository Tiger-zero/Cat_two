package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/usememos/memos/core/memopayload"
	"github.com/usememos/memos/core/review"
	apipb "github.com/usememos/memos/proto/gen/api"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/server/auth"
	"github.com/usememos/memos/store"
)

// GetOrCreateDailyReview opens today's list without preloading any bodies.
func (s *APIService) GetOrCreateDailyReview(ctx context.Context, _ *apipb.GetOrCreateDailyReviewRequest) (*apipb.ReviewDay, error) {
	return s.dailyReview(ctx, "", "", 0)
}

// SetReviewState applies a forward-only progress update to today's list.
func (s *APIService) SetReviewState(ctx context.Context, req *apipb.SetReviewStateRequest) (*apipb.ReviewDay, error) {
	if req.State != apipb.ReviewState_REVIEW_STATE_SKIPPED && req.State != apipb.ReviewState_REVIEW_STATE_READ {
		return nil, status.Error(codes.InvalidArgument, "invalid review state")
	}
	uid, err := ExtractMemoUIDFromName(req.Memo)
	if err != nil || req.Day == "" {
		return nil, status.Error(codes.InvalidArgument, "review day and memo are required")
	}
	return s.dailyReview(ctx, req.Day, uid, req.State)
}

// The review protocol never exposes the internal row ID in MemoRevision.
func reviewMemoRevision(memo *store.Memo) string {
	digest := sha256.Sum256([]byte(memo.UID + "/" + MemoRevision(memo)))
	return hex.EncodeToString(digest[:])
}

// GetReviewItem projects a single authorized body and local attachments. Do
// not use the normal memo projection: it also hydrates related memo previews.
func (s *APIService) GetReviewItem(ctx context.Context, req *apipb.GetReviewItemRequest) (*apipb.ReviewItem, error) {
	uid, err := ExtractMemoUIDFromName(req.Memo)
	if err != nil || req.Day == "" {
		return nil, status.Error(codes.InvalidArgument, "review day and memo are required")
	}
	day, err := s.loadReview(ctx, req.Day, uid, 0)
	if err != nil {
		return nil, err
	}
	matches := func(entry store.ReviewEntry) bool { return entry.UID == uid }
	target := uid
	if req.ShowSource {
		target = day.SourceUID
	}
	if target == "" || !slices.ContainsFunc(day.Items, matches) {
		return &apipb.ReviewItem{Review: projectReviewDay(day)}, nil
	}

	owner := auth.GetUserID(ctx)
	scope := &store.MemoAccessScope{UserID: &owner}
	memo, err := s.Store.GetMemo(ctx, &store.FindMemo{UID: &target, Access: scope, ExcludeComments: true})
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to read review item")
	}
	var body *apipb.Memo
	if memo != nil {
		files, err := s.Store.ListAttachments(ctx, &store.FindAttachment{MemoID: &memo.ID, CreatorID: &owner, Access: scope})
		if err != nil {
			return nil, status.Error(codes.Internal, "failed to load review attachments")
		}
		body = &apipb.Memo{
			Name: buildMemoName(target), Content: memo.Content, CreateTime: timestamppb.New(time.Unix(memo.CreatedTs, 0)),
			Revision: reviewMemoRevision(memo), Tags: memopayload.LeafTagPaths(memo.Payload.GetTags()),
		}
		for _, file := range files {
			if file.StorageType == storepb.AttachmentStorageType_LOCAL {
				body.Attachments = append(body.Attachments, &apipb.Attachment{
					Name: AttachmentNamePrefix + file.UID, Filename: file.Filename, Type: file.Type, Size: file.Size,
				})
			}
		}
	}

	// File reads can race a trash operation, a change in privacy, or midnight.
	day, err = s.loadReview(ctx, req.Day, uid, 0)
	if err != nil {
		return nil, err
	}
	result := &apipb.ReviewItem{Review: projectReviewDay(day)}
	if body != nil && slices.ContainsFunc(day.Items, matches) && (!req.ShowSource || day.SourceUID == target) {
		if !req.ShowSource && day.SourceUID != "" {
			body.AnnotationOf = buildMemoName(day.SourceUID)
		}
		result.Memo = body
		result.RecentlySelected = day.RecentlySelected
	}
	return result, nil
}

func (s *APIService) dailyReview(ctx context.Context, day, uid string, state apipb.ReviewState) (*apipb.ReviewDay, error) {
	batch, err := s.loadReview(ctx, day, uid, state)
	if err != nil {
		return nil, err
	}
	return projectReviewDay(batch), nil
}

func (s *APIService) loadReview(ctx context.Context, day, uid string, state apipb.ReviewState) (*store.ReviewDay, error) {
	owner, err := browserUserID(ctx)
	if err != nil {
		return nil, err
	}
	batch, err := review.Daily(ctx, s.Store, owner, time.Now(), day, uid, int32(state))
	switch {
	case errors.Is(err, review.ErrExpired):
		return nil, status.Error(codes.FailedPrecondition, "review day expired")
	case errors.Is(err, review.ErrPrivacy):
		return nil, status.Error(codes.PermissionDenied, "review privacy cannot be verified")
	case err != nil:
		return nil, status.Error(codes.Internal, "failed to load daily review")
	}
	if batch.Changed {
		if batch.ProgressOnly {
			s.SSEHub.publish([]byte(reviewProgressSSEFrame))
		} else {
			s.SSEHub.publishReviewChanged()
		}
	}
	return batch, nil
}

func projectReviewDay(batch *store.ReviewDay) *apipb.ReviewDay {
	result := &apipb.ReviewDay{Day: batch.Day, Version: batch.Version, TotalCount: int32(len(batch.Items))}
	for _, entry := range batch.Items {
		result.Items = append(result.Items, &apipb.ReviewEntry{Memo: buildMemoName(entry.UID), State: apipb.ReviewState(entry.State)})
		if entry.State != 0 {
			result.ProcessedCount++
		}
	}
	return result
}
