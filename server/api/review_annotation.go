package api

import (
	"context"
	"slices"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/store"
)

// CreateReviewAnnotation confirms only the new resource name. Reading progress
// is a separate, retryable operation after the client receives confirmation.
func (s *APIService) CreateReviewAnnotation(ctx context.Context, req *apipb.CreateReviewAnnotationRequest) (*apipb.CreateReviewAnnotationResponse, error) {
	if _, err := browserUserID(ctx); err != nil {
		return nil, err
	}
	if req.Day == "" || req.ExpectedRevision == "" || !req.Create.GetIdempotent() || req.Create.GetMemo().GetAnnotationOf() == "" {
		return nil, status.Error(codes.InvalidArgument, "review day, source revision and idempotent annotation are required")
	}
	memo, err := s.createTopLevelMemo(ctx, req.Create, req)
	if err != nil {
		return nil, err
	}
	return &apipb.CreateReviewAnnotationResponse{MemoName: memo.Name}, nil
}

func currentReviewDay(day string) bool {
	return day == store.ReviewMidnight(time.Now()).Format(time.DateOnly)
}

// A lost reply can be reconciled even after midnight or a source edit. Never
// rehydrate the body or the normal memo response with its relation snippets.
func (s *APIService) confirmReviewAnnotation(ctx context.Context, req *apipb.CreateReviewAnnotationRequest, existing *store.Memo) (*apipb.Memo, error) {
	// Every new memo starts at revision one. The creation digest remains
	// unchanged on edits, so the digest alone cannot confirm the original.
	if existing.Revision != 1 {
		return nil, memoAlreadyExists(existing.UID)
	}
	source, err := s.getAnnotationTarget(ctx, existing.CreatorID, req.Create.Memo.AnnotationOf)
	if err != nil {
		return nil, err
	}
	if currentReviewDay(req.Day) {
		batch, err := s.dailyReview(ctx, req.Day, source.UID, 0)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(batch.Items, func(entry *apipb.ReviewEntry) bool { return entry.Memo == req.Create.Memo.AnnotationOf }) {
			return nil, status.Error(codes.FailedPrecondition, "review item unavailable")
		}
	}
	saved, err := s.Store.GetMemo(ctx, &store.FindMemo{
		ID: &existing.ID, AnnotationTargetID: &source.ID, ExcludeContent: true,
		Access: &store.MemoAccessScope{UserID: &existing.CreatorID},
	})
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to verify review annotation")
	}
	if saved == nil || saved.Revision != existing.Revision {
		return nil, memoAlreadyExists(existing.UID)
	}
	return &apipb.Memo{Name: buildMemoName(existing.UID)}, nil
}
