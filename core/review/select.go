// Package review selects daily review identifiers without reading note bodies.
package review

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"slices"
	"strings"
	"time"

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
	today := store.ReviewMidnight(now)
	window := today.AddDate(0, 0, -7)
	seed := today.Format(time.DateOnly) + "/"
	eligible, err := store.ReviewEligibility(rules.Tags, memos, today.Unix(), rules.allows)
	if err != nil {
		return nil, err
	}

	const limit = 8
	best := make([]rank, 0, limit+1)
	for id, m := range memos {
		if !eligible(id) {
			continue
		}
		r := rank{uid: m.UID, shuffle: sha256.Sum256([]byte(seed + m.UID))}
		if last := history[m.UID]; !last.Before(window) && last.Before(today) {
			r.lastDay = last.In(today.Location()).Format(time.DateOnly)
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

func (r Rules) allows(tags []string) bool {
	included := len(r.Include) == 0
	for _, tag := range tags {
		if matchesBranch(tag, r.Exclude) {
			return false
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
