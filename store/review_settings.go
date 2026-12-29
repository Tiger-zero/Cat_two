package store

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"

	"github.com/pkg/errors"

	"github.com/usememos/memos/markdown/parser"
)

// ErrInvalidReviewRule rejects unsupported ranges and ambiguous tag filters.
var ErrInvalidReviewRule = errors.New("invalid review rule")

// ReviewRule is the ordinary scope used when selecting a new batch.
type ReviewRule struct {
	Count            int32
	Months           int32
	Include, Exclude []string
	Untagged         bool
}

// ReviewSettings separates the next batch's scope from immediate privacy.
type ReviewSettings struct {
	Version     int64
	Current     ReviewRule
	Pending     *ReviewRule
	PendingDay  string
	Never       []string
	NeedsReview bool
}

func validBranches(branches []string) bool {
	for _, branch := range branches {
		if !parser.ValidTagPath(branch) {
			return false
		}
	}
	return true
}

func (r ReviewRule) valid() bool {
	return (r.Count == 4 || r.Count == 8 || r.Count == 12) &&
		slices.Contains([]int32{0, 1, 3, 6, 12}, r.Months) && (!r.Untagged || len(r.Include) == 0) &&
		validBranches(r.Include) && validBranches(r.Exclude)
}

// Resolve projects pending changes without writing on reads. Incrementing the
// visible version also rejects saves from a dialog left open across activation.
func (s *ReviewSettings) Resolve(day string) error {
	if s.Version < 1 || !s.Current.valid() || !validBranches(s.Never) || (s.Pending == nil) != (s.PendingDay == "") {
		return ErrReviewPrivacy
	}
	if s.Pending != nil {
		if _, err := time.Parse(time.DateOnly, s.PendingDay); err != nil || !s.Pending.valid() {
			return ErrReviewPrivacy
		}
		if day >= s.PendingDay {
			s.Current, s.Pending, s.PendingDay = *s.Pending, nil, ""
			s.Version++
		}
	}
	return nil
}

// GetReviewSettings reads the owner's rules without creating a review day.
func (s *Store) GetReviewSettings(ctx context.Context, owner int32, now time.Time) (*ReviewSettings, error) {
	settings, _, err := s.driver.GetReviewSettings(ctx, nil, owner, ReviewMidnight(now).Format(time.DateOnly))
	return settings, err
}

func (s *Store) updateReviewSettings(ctx context.Context, owner int32, now time.Time, expected int64, edit func(*ReviewSettings, bool)) (*ReviewSettings, error) {
	today := ReviewMidnight(now)
	ctx, cancel := context.WithTimeoutCause(ctx, today.AddDate(0, 0, 1).Sub(now), ErrMemoRevisionConflict)
	defer cancel()
	var settings *ReviewSettings
	err := s.runSerializable(ctx, func(tx *sql.Tx) error {
		current, exists, err := s.driver.GetReviewSettings(ctx, tx, owner, today.Format(time.DateOnly))
		if err != nil {
			return err
		}
		if current.Version != expected {
			return ErrMemoRevisionConflict
		}
		edit(current, exists)
		current.Version++
		settings = current
		return s.driver.SaveReviewSettingsTx(ctx, tx, owner, now, current)
	})
	if err != nil {
		if cause := context.Cause(ctx); cause != nil {
			return nil, cause
		}
		return nil, err
	}
	return settings, nil
}

// A rule is a set of paths. Keep comparisons stable after merges and reordering.
func canonicalPaths(paths []string) []string {
	paths = slices.Clone(paths)
	slices.Sort(paths)
	return slices.Compact(paths)
}

func (r ReviewRule) equal(other ReviewRule) bool {
	return r.Count == other.Count && r.Months == other.Months && r.Untagged == other.Untagged &&
		slices.Equal(r.Include, other.Include) && slices.Equal(r.Exclude, other.Exclude)
}

// SaveReviewSettings applies privacy changes now. Once a batch exists, even
// an empty one, saving its current rule cancels any scheduled change.
func (s *Store) SaveReviewSettings(ctx context.Context, owner int32, now time.Time, expected int64, rule ReviewRule, never []string) (*ReviewSettings, error) {
	if !rule.valid() || !validBranches(never) {
		return nil, ErrInvalidReviewRule
	}
	if !s.reviewTagMu.TryRLock() {
		return nil, ErrMemoRevisionConflict
	}
	defer s.reviewTagMu.RUnlock()
	rule.Include, rule.Exclude = canonicalPaths(rule.Include), canonicalPaths(rule.Exclude)
	return s.updateReviewSettings(ctx, owner, now, expected, func(settings *ReviewSettings, exists bool) {
		settings.Never, settings.NeedsReview = canonicalPaths(never), false
		settings.Pending, settings.PendingDay = nil, ""
		if !exists {
			settings.Current = rule
		} else if !rule.equal(settings.Current) {
			settings.Pending = &rule
			settings.PendingDay = ReviewMidnight(now).AddDate(0, 0, 1).Format(time.DateOnly)
		}
	})
}

func inBranch(tag, branch string) bool {
	return tag == branch || strings.HasPrefix(tag, branch+"/")
}

func matchesAny(tags, paths []string) bool {
	for _, tag := range tags {
		for _, path := range paths {
			if inBranch(tag, path) {
				return true
			}
		}
	}
	return false
}

func (r ReviewRule) allows(tags []string) bool {
	if r.Untagged {
		return len(tags) == 0
	}
	return !matchesAny(tags, r.Exclude) && (len(r.Include) == 0 || matchesAny(tags, r.Include))
}

// moveBranch prepares a new mapping in memory. A deletion has no safe
// destination, so keep the old paths for the owner to review.
func (s *ReviewSettings) moveBranch(from, to string) bool {
	lists := []*[]string{&s.Never, &s.Current.Include, &s.Current.Exclude}
	if s.Pending != nil {
		lists = append(lists, &s.Pending.Include, &s.Pending.Exclude)
	}
	affected := false
	for _, paths := range lists {
		for i, path := range *paths {
			if inBranch(path, from) {
				affected = true
				if to != "" {
					// Trash and Markdown history can restore the original tag.
					// Only the owner may lift its privacy exclusion.
					if paths == &s.Never {
						*paths = append(*paths, path)
					}
					(*paths)[i] = to + strings.TrimPrefix(path, from)
				}
			} else if inBranch(from, path) && !inBranch(to, path) {
				// A sub-branch moved outside a broader rule. Preserve both.
				affected = true
				if to != "" {
					*paths = append(*paths, to)
				}
			}
		}
		*paths = canonicalPaths(*paths)
	}
	return affected
}

// ReviewTagCheck examines a memo's tags before committing a bulk tag edit.
type ReviewTagCheck func(before, after []string) error

// WithReviewTagEdit pauses affected rules before any path changes so a crash
// or partial rename cannot silently widen privacy. The callback reuses the
// payloads already read by the editor, avoiding another scan of the notes.
func (s *Store) WithReviewTagEdit(ctx context.Context, owner int32, from, to string, mutate func(ReviewTagCheck) (int, error)) (int, error) {
	check := func(_, _ []string) error { return nil }
	if from == "" || from == to {
		return mutate(check)
	}
	s.reviewTagMu.Lock()
	defer s.reviewTagMu.Unlock()
	next, err := s.GetReviewSettings(ctx, owner, time.Now())
	if errors.Is(err, ErrReviewPrivacy) {
		// Malformed rules already block review. Leave ordinary edits available.
		return mutate(check)
	}
	if err != nil {
		return 0, err
	}
	mapped := next.moveBranch(from, to)
	var paused *ReviewSettings
	pause := func() error {
		if paused != nil {
			return nil
		}
		var err error
		paused, err = s.updateReviewSettings(ctx, owner, time.Now(), next.Version, func(settings *ReviewSettings, _ bool) {
			settings.NeedsReview = true
		})
		return err
	}
	if mapped {
		if err := pause(); err != nil {
			return 0, err
		}
	}
	tags, err := s.reviewTags(ctx, owner)
	if err != nil {
		return 0, err
	}
	blur, err := blurPatterns(tags)
	if err == nil && len(tags.GetTags()) > 0 {
		check = func(before, after []string) error {
			if !next.NeedsReview && reviewHidden(before, tags, blur) && !reviewHidden(after, tags, blur) && !matchesAny(after, next.Never) {
				next.NeedsReview = true
				return pause()
			}
			return nil
		}
	}
	count, err := mutate(check)
	if err != nil || paused == nil || !mapped || (count > 0 && to == "") {
		return count, err
	}
	_, err = s.updateReviewSettings(ctx, owner, time.Now(), paused.Version, func(settings *ReviewSettings, _ bool) {
		if count > 0 {
			settings.Current, settings.Pending, settings.Never = next.Current, next.Pending, next.Never
		}
		settings.NeedsReview = next.NeedsReview
	})
	return count, err
}
