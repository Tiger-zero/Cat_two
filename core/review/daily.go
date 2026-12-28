package review

import (
	"context"
	"time"

	"github.com/pkg/errors"

	"github.com/usememos/memos/store"
)

var (
	// ErrExpired rejects reads and updates for any day other than today.
	ErrExpired = errors.New("daily review expired")
	// ErrPrivacy indicates tag rules that cannot be evaluated safely.
	ErrPrivacy = store.ErrReviewPrivacy
)

// Daily opens today's batch or reads/advances an item in an existing batch.
// Rank at most once per opener, outside the SQLite write lock. The committing
// transaction checks the shortlist again or returns the concurrent winner.
func Daily(ctx context.Context, db *store.Store, owner int32, now time.Time, day, uid string, state int32) (*store.ReviewDay, error) {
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
	memos, err := db.ListReviewMemos(ctx, owner)
	if err != nil {
		return nil, err
	}
	tags, history, err := db.ReviewInputs(ctx, owner, today)
	if err != nil {
		return nil, err
	}
	req.Candidates, err = SelectDailyCandidates(now, Rules{Tags: tags}, memos, history)
	if err != nil {
		return nil, err
	}
	return db.ApplyReview(ctx, &req)
}
