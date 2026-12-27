package review

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

func TestSelectDailyCandidates(t *testing.T) {
	// Shanghai midnight is still the previous UTC date.
	day := time.Date(2026, 12, 26, 16, 0, 0, 0, time.UTC)
	memos := map[int32]store.ReviewMemo{
		1: {UID: "yesterday", CreatedTs: day.Unix() - 1},
		2: {UID: "today", CreatedTs: day.Unix()},
		3: {UID: "future", CreatedTs: day.Unix() + 1},
		4: {UID: "note", Tags: []string{"工作/报价"}},
		5: {UID: "annotation", SourceID: new(int32(4))},
		6: {UID: "missing", SourceID: new(int32(99))},
		7: {UID: "cycle", SourceID: new(int32(8))},
		8: {UID: "back", SourceID: new(int32(7))},
		9: {UID: "note", Tags: []string{"工作/报价"}},
	}
	got, err := SelectDailyCandidates(day, Rules{}, memos, nil)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"yesterday", "note", "annotation"}, got)
	again, err := SelectDailyCandidates(day.Add(23*time.Hour), Rules{}, memos, nil)
	require.NoError(t, err)
	require.Equal(t, got, again)
	empty, err := SelectDailyCandidates(day, Rules{}, nil, nil)
	require.NoError(t, err)
	require.Empty(t, empty)
}

func TestReviewTagPrivacy(t *testing.T) {
	day := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	memos := map[int32]store.ReviewMemo{
		1: {UID: "private", Tags: []string{"工作", "工作/报价"}},
		2: {UID: "annotation", SourceID: new(int32(1)), Tags: []string{"工作"}},
		3: {UID: "indirect", SourceID: new(int32(2))},
		4: {UID: "sibling", Tags: []string{"工作室"}},
		5: {UID: "child", Tags: []string{"工作/计划"}},
	}
	for _, tc := range []struct {
		name  string
		rules Rules
		want  []string
	}{
		{"branch", Rules{Include: []string{"工作"}, Exclude: []string{"工作/报价"}}, []string{"child"}},
		{"exact blur", Rules{Tags: &storepb.TagsUserSetting{Tags: map[string]*storepb.UserTagMetadata{
			"工作/报价": {BlurContent: true},
		}}}, []string{"sibling", "child"}},
		{"overlapping blur wins", Rules{Tags: &storepb.TagsUserSetting{Tags: map[string]*storepb.UserTagMetadata{
			"工作/报价": {}, "工作/.*": {}, "工作/(报价|合同)": {BlurContent: true},
		}}}, []string{"sibling", "child"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SelectDailyCandidates(day, tc.rules, memos, nil)
			require.NoError(t, err)
			require.ElementsMatch(t, tc.want, got)
		})
	}
	for _, pattern := range []string{"(", "(?i)ABC", "\\s+", "[^]密]?", "秘{01}密"} {
		rules := Rules{Tags: &storepb.TagsUserSetting{Tags: map[string]*storepb.UserTagMetadata{
			"工作/报价": {}, "工作/.*": {}, pattern: {BlurContent: true},
		}}}
		got, err := SelectDailyCandidates(day, rules, memos, nil)
		require.Error(t, err)
		require.Empty(t, got)
	}
}

func TestReviewBlurAcrossRegexDialects(t *testing.T) {
	// JS matches this tag with two dots (two UTF-16 units), Go uses one rune.
	memos := map[int32]store.ReviewMemo{1: {UID: "hidden", Tags: []string{"日记/🌱"}}, 2: {UID: "visible"}}
	rules := Rules{Tags: &storepb.TagsUserSetting{Tags: map[string]*storepb.UserTagMetadata{
		"日记/..": {BlurContent: true},
	}}}
	got, err := SelectDailyCandidates(time.Unix(86400, 0), rules, memos, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"visible"}, got)
}

func TestDailySelectionWindowAndLimit(t *testing.T) {
	midnight := time.Date(2026, 12, 26, 16, 0, 0, 0, time.UTC)
	now := midnight.Add(20 * time.Hour)
	memos := make(map[int32]store.ReviewMemo)
	for i := range int32(10) {
		memos[i+1] = store.ReviewMemo{UID: fmt.Sprintf("card-%d", i)}
	}
	history := map[string]time.Time{
		"card-6": midnight.AddDate(0, 0, -7),
		"card-7": midnight.AddDate(0, 0, -6),
		"card-8": midnight.AddDate(0, 0, -1),
		"card-9": midnight.Add(-time.Second),
	}
	got, err := SelectDailyCandidates(now, Rules{}, memos, history)
	require.NoError(t, err)
	require.Len(t, got, 8)
	require.ElementsMatch(t, []string{"card-0", "card-1", "card-2", "card-3", "card-4", "card-5"}, got[:6])
	require.Equal(t, []string{"card-6", "card-7"}, got[6:])

	// Selections on the same Shanghai date have equal priority regardless of time.
	history["card-7"] = history["card-6"].Add(23 * time.Hour)
	tied, err := SelectDailyCandidates(now, Rules{}, memos, history)
	require.NoError(t, err)
	history["card-6"], history["card-7"] = history["card-7"], history["card-6"]
	swapped, err := SelectDailyCandidates(now, Rules{}, memos, history)
	require.NoError(t, err)
	require.Equal(t, tied, swapped)

	// Nothing before the seven-day window should change today's shuffle.
	for uid := range history {
		history[uid] = midnight.AddDate(0, 0, -7).Add(-time.Second)
	}
	fresh, err := SelectDailyCandidates(now, Rules{}, memos, history)
	require.NoError(t, err)
	require.Len(t, fresh, 8)
	again, err := SelectDailyCandidates(midnight, Rules{}, memos, nil)
	require.NoError(t, err)
	require.Equal(t, fresh, again)
	next, err := SelectDailyCandidates(midnight.AddDate(0, 0, 1), Rules{}, memos, nil)
	require.NoError(t, err)
	require.NotEqual(t, fresh, next)
}
