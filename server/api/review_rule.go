package api

import (
	"context"
	"errors"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/store"
)

// GetReviewRule reads settings independently of today's batch.
func (s *APIService) GetReviewRule(ctx context.Context, _ *apipb.GetReviewRuleRequest) (*apipb.ReviewSettings, error) {
	owner, err := s.reviewOwner(ctx)
	if err != nil {
		return nil, err
	}
	return reviewSettings(s.Store.GetReviewSettings(ctx, owner, time.Now()))
}

// SaveReviewRule applies exclusions immediately while preserving the day's order.
func (s *APIService) SaveReviewRule(ctx context.Context, req *apipb.SaveReviewRuleRequest) (*apipb.ReviewSettings, error) {
	owner, err := s.reviewOwner(ctx)
	if err != nil {
		return nil, err
	}
	r := req.Rule
	if r == nil || req.ExpectedVersion <= 0 {
		return nil, status.Error(codes.InvalidArgument, "review rule and version are required")
	}
	rule := store.ReviewRule{Count: r.Count, Months: r.Months, Include: r.Include, Exclude: r.Exclude, Untagged: r.Untagged}
	result, err := reviewSettings(s.Store.SaveReviewSettings(ctx, owner, time.Now(), req.ExpectedVersion, rule, req.Never))
	if err == nil {
		s.SSEHub.publishReviewChanged()
	}
	return result, err
}

func reviewSettings(settings *store.ReviewSettings, err error) (*apipb.ReviewSettings, error) {
	switch {
	case errors.Is(err, store.ErrMemoRevisionConflict):
		return nil, status.Error(codes.Aborted, "review settings have changed")
	case errors.Is(err, store.ErrInvalidReviewRule):
		return nil, status.Error(codes.InvalidArgument, "invalid review rule")
	case err != nil:
		return nil, status.Error(codes.Internal, "review settings unavailable")
	}
	project := func(r store.ReviewRule) *apipb.ReviewRule {
		return &apipb.ReviewRule{Count: r.Count, Months: r.Months, Include: r.Include, Exclude: r.Exclude, Untagged: r.Untagged}
	}
	result := &apipb.ReviewSettings{
		Version: settings.Version, Current: project(settings.Current), Never: settings.Never, NeedsReview: settings.NeedsReview,
	}
	if settings.Pending != nil {
		result.Pending = project(*settings.Pending)
		result.PendingDay = settings.PendingDay
	}
	return result, nil
}
