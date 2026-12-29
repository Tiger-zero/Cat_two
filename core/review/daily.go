package review

import (
	"context"
	"time"

	"github.com/pkg/errors"

	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

var (
	// ErrExpired rejects reads and updates for any day other than today.
	ErrExpired = errors.New("daily review expired")
	// ErrPrivacy indicates tag rules that cannot be evaluated safely.
	ErrPrivacy = store.ErrReviewPrivacy
)

// DailyStore coordinates candidate selection and commits progress for one day.
type DailyStore interface {
	ApplyReview(ctx context.Context, req *store.ReviewMutation) (*store.ReviewDay, error)
	GetReviewSettings(ctx context.Context, owner int32, now time.Time) (*store.ReviewSettings, error)
	OpenReview(ctx context.Context, req store.ReviewMutation, selectCandidates func() ([]string, error)) (*store.ReviewDay, error)
	ListReviewMemos(ctx context.Context, owner int32) (map[int32]store.ReviewMemo, error)
	ReviewInputs(ctx context.Context, owner int32, today time.Time) (*storepb.TagsUserSetting, map[string]time.Time, error)
}

// Daily opens today's batch or reads/advances an item in an existing batch.
// Rank outside the write lock, retrying only on a settings conflict. The committing
// transaction checks the shortlist again or returns the concurrent winner.
func Daily(ctx context.Context, db DailyStore, owner int32, now time.Time, day, uid string, state int32) (*store.ReviewDay, error) {
	today := store.ReviewMidnight(now)
	// A blocked writer must not commit a previous day's progress after midnight.
	ctx, cancel := context.WithTimeoutCause(ctx, today.AddDate(0, 0, 1).Sub(now), ErrExpired)
	defer cancel()
	if day != "" && day != today.Format(time.DateOnly) {
		return nil, ErrExpired
	}
	if (day == "") != (uid == "") || state < 0 || state > 2 || (uid == "" && state != 0) {
		return nil, store.ErrMemoMutationConflict
	}
	req := store.ReviewMutation{UserID: owner, Today: today, NowTs: now.Unix(), UID: uid, State: state}
	batch, err := db.ApplyReview(ctx, &req)
	if err != nil || batch != nil {
		return batch, err
	}
	if day != "" {
		return nil, ErrExpired
	}
	for conflicts := 0; conflicts < 3; {
		settings, err := db.GetReviewSettings(ctx, owner, now)
		if err != nil {
			return nil, err
		}
		if settings.NeedsReview {
			return nil, ErrPrivacy
		}
		req.RuleVersion = settings.Version
		batch, err = db.OpenReview(ctx, req, func() ([]string, error) {
			memos, err := db.ListReviewMemos(ctx, owner)
			if err != nil {
				return nil, err
			}
			tags, history, err := db.ReviewInputs(ctx, owner, today)
			if err != nil {
				return nil, err
			}
			rules := Rules{Tags: tags, ReviewRule: settings.Current, Never: settings.Never}
			return SelectDailyCandidates(now, rules, memos, history)
		})
		if errors.Is(err, store.ErrMemoRevisionConflict) {
			conflicts++
		} else if err != nil || batch != nil {
			return batch, err
		}
		// A cancelled opener may have left no batch. Retry with our own context.
	}
	return nil, store.ErrMemoRevisionConflict
}
