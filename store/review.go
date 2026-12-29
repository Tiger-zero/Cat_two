package store

import (
	"context"
	"database/sql"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/pkg/errors"

	storepb "github.com/usememos/memos/proto/gen/store"
)

var shanghaiZone = sync.OnceValue(func() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		// A minimal installation without zoneinfo should still allow note writes.
		return time.FixedZone("Asia/Shanghai", 8*60*60)
	}
	return loc
})

// ShanghaiLocation supplies the common calendar for searches, statistics and daily reviews.
func ShanghaiLocation() *time.Location { return shanghaiZone() }

// ReviewMidnight is the common boundary for selection and transactional invalidation.
func ReviewMidnight(now time.Time) time.Time {
	loc := ShanghaiLocation()
	y, m, d := now.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc)
}

// ReviewDay contains only the still-visible entries, in their original order.
type ReviewDay struct {
	Day          string
	Version      int64
	Items        []ReviewEntry
	Changed      bool
	ProgressOnly bool

	// Projected only for a requested, still authorized entry.
	SourceUID        string
	RecentlySelected bool
}

// ReviewEntry identifies one card without copying the memo body.
type ReviewEntry struct {
	UID   string
	State int32
}

// ReviewMutation combines a day lookup with optional forward-only progress.
// A non-nil Candidates slice allows initial creation, even when empty.
type ReviewMutation struct {
	UserID      int32
	Today       time.Time
	NowTs       int64
	UID         string
	State       int32
	Candidates  []string
	RuleVersion int64
}

// OpenReview coordinates first opens without sharing a caller's permissions or
// progress. A nil result without an error means a previous opener left no batch.
func (s *Store) OpenReview(ctx context.Context, req ReviewMutation, selectCandidates func() ([]string, error)) (*ReviewDay, error) {
	type selectionKey struct {
		owner   int32
		day     time.Time
		version int64
	}
	key := selectionKey{req.UserID, req.Today, req.RuleVersion}
	done := make(chan struct{})
	active, waiting := s.reviewOpenings.LoadOrStore(key, done)
	if waiting {
		select {
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		case <-active.(chan struct{}):
		}
	} else {
		defer close(done)
		defer s.reviewOpenings.Delete(key)
	}
	// The creator may have finished just before LoadOrStore.
	batch, err := s.ApplyReview(ctx, &req)
	if err != nil || batch != nil || waiting {
		return batch, err
	}
	req.Candidates, err = selectCandidates()
	if err != nil {
		return nil, err
	}
	return s.ApplyReview(ctx, &req)
}

// ApplyReview serializes authorization, invalidation, and progress.
func (s *Store) ApplyReview(ctx context.Context, req *ReviewMutation) (*ReviewDay, error) {
	var result *ReviewDay
	err := s.runSerializable(ctx, func(tx *sql.Tx) error {
		if err := context.Cause(ctx); err != nil {
			return err
		}
		var err error
		result, err = s.driver.ApplyReviewTx(ctx, tx, req)
		return err
	})
	if err != nil {
		if cause := context.Cause(ctx); cause != nil {
			return nil, cause
		}
		return nil, err
	}
	return result, nil
}

func (s *Store) reviewTags(ctx context.Context, owner int32) (*storepb.TagsUserSetting, error) {
	settings, err := s.ListUserSettings(ctx, &FindUserSetting{UserID: &owner, Key: storepb.UserSetting_TAGS})
	if err != nil || len(settings) == 0 {
		return nil, err
	}
	return settings[0].GetTags(), nil
}

// ReviewInputs bypasses cached settings and reads the previous seven Shanghai days.
func (s *Store) ReviewInputs(ctx context.Context, owner int32, today time.Time) (*storepb.TagsUserSetting, map[string]time.Time, error) {
	tags, err := s.reviewTags(ctx, owner)
	if err != nil {
		return nil, nil, err
	}
	history, err := s.driver.ReviewHistory(ctx, owner, today)
	return tags, history, err
}

// ErrReviewPrivacy indicates settings that cannot be evaluated safely.
var ErrReviewPrivacy = errors.New("review privacy rules require verification")

// ReviewEligibility checks the same source chains and privacy rules during
// selection and inside SQLite transactions that can hide a card. A zero
// cutoff applies privacy alone, including to cards written today.
func ReviewEligibility(tags *storepb.TagsUserSetting, memos map[int32]ReviewMemo, today time.Time, rule *ReviewRule, never []string) (func(int32) bool, error) {
	blur, err := blurPatterns(tags)
	if err != nil {
		return nil, err
	}
	cutoff := today.Unix()
	var start int64
	if rule != nil && rule.Months > 0 {
		// AddDate normalizes a missing 31st into the following month. Walk
		// from the target month's first day and clamp to its last day instead.
		first := today.AddDate(0, -int(rule.Months), 1-today.Day())
		last := first.AddDate(0, 1, -1).Day()
		start = first.AddDate(0, 0, min(today.Day(), last)-1).Unix()
	}
	// Mark a visit as ineligible until the entire source chain is verified.
	// This rejects cycles and checks shared sources only once.
	checked := make(map[int32]bool, len(memos))
	var eligible func(int32) bool
	eligible = func(id int32) bool {
		if ok, seen := checked[id]; seen {
			return ok
		}
		checked[id] = false
		m, found := memos[id]
		if !found || m.UID == "" || (!today.IsZero() && m.CreatedTs >= cutoff) || reviewHidden(m.Tags, tags, blur) || matchesAny(m.Tags, never) {
			return false
		}
		if rule != nil && ((rule.Months > 0 && m.CreatedTs < start) || !rule.allows(m.Tags)) {
			return false
		}
		checked[id] = m.SourceID == nil || eligible(*m.SourceID)
		return checked[id]
	}

	return eligible, nil
}

func reviewHidden(tags []string, settings *storepb.TagsUserSetting, blur []*regexp.Regexp) bool {
	for _, tag := range tags {
		if settings.GetTags()[tag].GetBlurContent() {
			return true
		}
		// JavaScript counts UTF-16 units. A supplementary rune can match
		// two dots there but only one in Go.
		if len(blur) > 0 && strings.IndexFunc(tag, outsideBMP) >= 0 {
			return true
		}
		for _, pattern := range blur {
			if pattern.MatchString(tag) {
				return true
			}
		}
	}
	return false
}

func outsideBMP(r rune) bool { return r > 0xffff }

// Unlike the web's first-match display preference, any blur match vetoes a
// review. Reject dialect-specific syntax instead of guessing at JS semantics.
func blurPatterns(settings *storepb.TagsUserSetting) ([]*regexp.Regexp, error) {
	var patterns []*regexp.Regexp
	for key, meta := range settings.GetTags() {
		if !meta.GetBlurContent() || key == regexp.QuoteMeta(key) {
			continue
		}
		if strings.ContainsAny(key, "\\[]{}") || strings.Contains(key, "(?") || strings.IndexFunc(key, outsideBMP) >= 0 {
			return nil, ErrReviewPrivacy
		}
		pattern, err := regexp.Compile("^(?:" + key + ")$")
		if err != nil {
			return nil, ErrReviewPrivacy
		}
		patterns = append(patterns, pattern)
	}
	return patterns, nil
}
