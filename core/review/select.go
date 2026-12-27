// Package review selects daily review identifiers without reading note bodies.
package review

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/pkg/errors"

	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

// Rules combines the owner's current tag settings with optional tag branches.
type Rules struct {
	Tags    *storepb.TagsUserSetting
	Include []string
	Exclude []string
}

// SelectDailyCandidates returns up to eight UIDs from Store.ListReviewMemos.
// History maps each UID to its last selection before today's Shanghai day.
func SelectDailyCandidates(now time.Time, rules Rules, memos map[int32]store.ReviewMemo, history map[string]time.Time) ([]string, error) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return nil, errors.Wrap(err, "load review time zone")
	}
	year, month, day := now.In(loc).Date()
	today := time.Date(year, month, day, 0, 0, 0, 0, loc)
	window := today.AddDate(0, 0, -7)
	seed := today.Format(time.DateOnly) + "/"
	blur, err := blurPatterns(rules.Tags)
	if err != nil {
		return nil, err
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
		if !found || m.UID == "" || m.CreatedTs >= today.Unix() || !rules.allows(m.Tags, blur) {
			return false
		}
		checked[id] = m.SourceID == nil || eligible(*m.SourceID)
		return checked[id]
	}

	const limit = 8
	best := make([]rank, 0, limit+1)
	for id, m := range memos {
		if !eligible(id) {
			continue
		}
		r := rank{uid: m.UID, shuffle: sha256.Sum256([]byte(seed + m.UID))}
		if last := history[m.UID]; !last.Before(window) && last.Before(today) {
			r.lastDay = last.In(loc).Format(time.DateOnly)
		}
		pos, duplicate := slices.BinarySearchFunc(best, r, compareRank)
		if !duplicate && pos < limit {
			best = slices.Insert(best, pos, r)
			best = best[:min(len(best), limit)]
		}
	}
	uids := make([]string, len(best))
	for i, r := range best {
		uids[i] = r.uid
	}
	return uids, nil
}

type rank struct {
	uid     string
	lastDay string // Empty sorts before any recently selected day.
	shuffle [sha256.Size]byte
}

func compareRank(a, b rank) int {
	return cmp.Or(cmp.Compare(a.lastDay, b.lastDay), bytes.Compare(a.shuffle[:], b.shuffle[:]), cmp.Compare(a.uid, b.uid))
}

func (r Rules) allows(tags []string, blur []*regexp.Regexp) bool {
	included := len(r.Include) == 0
	for _, tag := range tags {
		if r.Tags.GetTags()[tag].GetBlurContent() || matchesBranch(tag, r.Exclude) {
			return false
		}
		// JavaScript counts UTF-16 units. A supplementary rune can match
		// two dots there but only one in Go.
		if len(blur) > 0 && strings.IndexFunc(tag, outsideBMP) >= 0 {
			return false
		}
		for _, pattern := range blur {
			if pattern.MatchString(tag) {
				return false
			}
		}
		included = included || matchesBranch(tag, r.Include)
	}
	return included
}

func matchesBranch(tag string, branches []string) bool {
	for _, branch := range branches {
		if tag == branch || strings.HasPrefix(tag, branch+"/") {
			return true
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
			return nil, errors.New("unsupported review blur pattern")
		}
		pattern, err := regexp.Compile("^(?:" + key + ")$")
		if err != nil {
			return nil, errors.New("invalid review blur pattern")
		}
		patterns = append(patterns, pattern)
	}
	return patterns, nil
}
