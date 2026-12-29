package review

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

func TestReviewWindow(t *testing.T) {
	for _, tc := range []struct {
		day, start string
		months     int32
	}{
		{"2024-03-31", "2024-02-29", 1},
		{"2025-03-31", "2025-02-28", 1},
		{"2025-01-30", "2024-10-30", 3},
		{"2025-08-31", "2025-02-28", 6},
		{"2024-02-29", "2023-02-28", 12},
	} {
		t.Run(tc.day, func(t *testing.T) {
			db, owner, _ := dailyFixture(t)
			ctx := t.Context()
			// UTC is still on the previous day at Shanghai midnight.
			midnight := func(day string) time.Time {
				d, err := time.Parse(time.DateOnly, day)
				require.NoError(t, err)
				return d.Add(-8 * time.Hour)
			}
			now, start := midnight(tc.day), midnight(tc.start)
			rule := store.ReviewRule{Count: 4, Months: tc.months, Untagged: true}
			_, err := db.SaveReviewSettings(ctx, owner, now, 1, rule, nil)
			require.NoError(t, err)
			for uid, ts := range map[string]int64{"before": start.Unix() - 1, "start": start.Unix(), "last": now.Unix() - 1, "today": now.Unix(), "tagged": start.Unix()} {
				m := &store.Memo{UID: uid, CreatorID: owner, CreatedTs: ts, Visibility: store.Private}
				if uid == "tagged" {
					m.Payload = &storepb.MemoPayload{Tags: []string{"读书"}}
				}
				_, err = db.CreateMemo(ctx, m)
				require.NoError(t, err)
			}
			batch, err := Daily(ctx, db, owner, now, "", "", 0)
			require.NoError(t, err)
			require.ElementsMatch(t, []store.ReviewEntry{{UID: "start"}, {UID: "last"}}, batch.Items)
		})
	}
}

func TestReviewSettingsCASAndPending(t *testing.T) {
	db, owner, now := dailyFixture(t)
	ctx := t.Context()
	initial, err := db.GetReviewSettings(ctx, owner, now)
	require.NoError(t, err)
	require.Equal(t, store.ReviewRule{Count: 8}, initial.Current)
	rule := store.ReviewRule{Count: 12, Include: []string{"工作", "生活"}, Exclude: []string{"工作/私人"}}
	first, err := db.SaveReviewSettings(ctx, owner, now, initial.Version, rule, nil)
	require.NoError(t, err)
	require.Nil(t, first.Pending)
	_, err = db.ApplyReview(ctx, &store.ReviewMutation{UserID: owner, Today: store.ReviewMidnight(now), NowTs: now.Unix(), Candidates: []string{}, RuleVersion: initial.Version})
	require.ErrorIs(t, err, store.ErrMemoRevisionConflict)
	for i := range 14 {
		_, err = db.CreateMemo(ctx, &store.Memo{UID: fmt.Sprintf("note-%d", i), CreatorID: owner, CreatedTs: 1, Visibility: store.Private, Payload: &storepb.MemoPayload{Tags: []string{"工作/项目"}}})
		require.NoError(t, err)
	}
	day, err := Daily(ctx, db, owner, now, "", "", 0)
	require.NoError(t, err)
	require.Len(t, day.Items, 12)
	var group sync.WaitGroup
	var results [2]error
	for i, n := range []int32{4, 8} {
		group.Go(func() {
			_, results[i] = db.SaveReviewSettings(ctx, owner, now, first.Version, store.ReviewRule{Count: n}, nil)
		})
	}
	group.Wait()
	require.ElementsMatch(t, []error{nil, store.ErrMemoRevisionConflict}, results[:])
	staged, err := db.GetReviewSettings(ctx, owner, now)
	require.NoError(t, err)
	require.NotNil(t, staged.Pending)
	require.Equal(t, "2026-12-28", staged.PendingDay)
	require.Equal(t, first.Current, staged.Current)
	cancelled, err := db.SaveReviewSettings(ctx, owner, now, staged.Version, first.Current, nil)
	require.NoError(t, err)
	require.Nil(t, cancelled.Pending)
	require.Empty(t, cancelled.PendingDay)
	staged, err = db.SaveReviewSettings(ctx, owner, now, cancelled.Version, store.ReviewRule{Count: 4}, nil)
	require.NoError(t, err)
	again, err := Daily(ctx, db, owner, now, "", "", 0)
	require.NoError(t, err)
	require.Equal(t, day.Items, again.Items)
	tomorrow := now.Add(time.Minute)
	next, err := Daily(ctx, db, owner, tomorrow, "", "", 0)
	require.NoError(t, err)
	require.Len(t, next.Items, 4)
	rolled, err := db.GetReviewSettings(ctx, owner, tomorrow)
	require.NoError(t, err)
	require.Nil(t, rolled.Pending)
	require.Equal(t, *staged.Pending, rolled.Current)
	_, err = db.SaveReviewSettings(ctx, owner, tomorrow, staged.Version, first.Current, nil)
	require.ErrorIs(t, err, store.ErrMemoRevisionConflict)
	generic, err := db.ListUserSettings(ctx, &store.FindUserSetting{UserID: &owner})
	require.NoError(t, err)
	require.Empty(t, generic)
}

func TestReviewSettingsInvalid(t *testing.T) {
	db, owner, now := dailyFixture(t)
	for _, r := range []store.ReviewRule{{}, {Count: 6}, {Count: 8, Months: 2}, {Count: 8, Untagged: true, Include: []string{"工作"}}, {Count: 8, Exclude: []string{"a//b"}}} {
		_, err := db.SaveReviewSettings(t.Context(), owner, now, 1, r, nil)
		require.ErrorIs(t, err, store.ErrInvalidReviewRule)
	}
	_, err := db.SaveReviewSettings(t.Context(), owner, now, 1, store.ReviewRule{Count: 8}, []string{"a b"})
	require.ErrorIs(t, err, store.ErrInvalidReviewRule)
}

func TestReviewTagEdit(t *testing.T) {
	db, owner, _ := dailyFixture(t)
	ctx, now := t.Context(), time.Now()
	rule := store.ReviewRule{Count: 8, Include: []string{"工作/项目", "工作室"}}
	first, err := db.SaveReviewSettings(ctx, owner, now, 1, rule, []string{"工作/保密", "新/工作/保密"})
	require.NoError(t, err)
	batch, err := Daily(ctx, db, owner, now, "", "", 0)
	require.NoError(t, err)
	require.Empty(t, batch.Items)
	_, err = db.SaveReviewSettings(ctx, owner, now, first.Version, store.ReviewRule{Count: 4, Exclude: []string{"工作"}}, first.Never)
	require.NoError(t, err)
	edit := func(_ store.ReviewTagCheck) (int, error) {
		_, err := Daily(ctx, db, owner, now, "", "", 0)
		require.ErrorIs(t, err, store.ErrReviewPrivacy)
		during, err := db.GetReviewSettings(ctx, owner, now)
		require.NoError(t, err)
		_, err = db.SaveReviewSettings(ctx, owner, now, during.Version, during.Current, nil)
		require.ErrorIs(t, err, store.ErrMemoRevisionConflict)
		return 1, nil
	}
	_, err = db.WithReviewTagEdit(ctx, owner, "工作", "新/工作", edit)
	require.NoError(t, err)
	moved, err := db.GetReviewSettings(ctx, owner, now)
	require.NoError(t, err)
	require.False(t, moved.NeedsReview)
	require.ElementsMatch(t, []string{"新/工作/项目", "工作室"}, moved.Current.Include)
	require.Equal(t, []string{"新/工作"}, moved.Pending.Exclude)
	require.Equal(t, []string{"工作/保密", "新/工作/保密"}, moved.Never)
	_, err = db.WithReviewTagEdit(ctx, owner, "新/工作", "", edit)
	require.NoError(t, err)
	paused, err := db.GetReviewSettings(ctx, owner, now)
	require.NoError(t, err)
	require.True(t, paused.NeedsReview)
	_, err = Daily(ctx, db, owner, now, "", "", 0)
	require.ErrorIs(t, err, store.ErrReviewPrivacy)
	_, err = db.SaveReviewSettings(ctx, owner, now, paused.Version, paused.Current, paused.Never)
	require.NoError(t, err)
	_, err = Daily(ctx, db, owner, now, "", "", 0)
	require.NoError(t, err)
}

func TestReviewTagPrivacyLoss(t *testing.T) {
	db, owner, _ := dailyFixture(t)
	ctx := t.Context()
	_, err := db.UpsertUserSetting(ctx, &storepb.UserSetting{UserId: owner, Key: storepb.UserSetting_TAGS, Value: &storepb.UserSetting_Tags{Tags: &storepb.TagsUserSetting{Tags: map[string]*storepb.UserTagMetadata{"旧/.*": {BlurContent: true}, "仍保密": {BlurContent: true}}}}})
	require.NoError(t, err)
	for _, to := range []string{"仍保密", "公开"} {
		_, err = db.WithReviewTagEdit(ctx, owner, "旧/标签", to, func(check store.ReviewTagCheck) (int, error) {
			require.NoError(t, check([]string{"旧/标签"}, []string{to}))
			return 1, nil
		})
		require.NoError(t, err)
		settings, err := db.GetReviewSettings(ctx, owner, time.Now())
		require.NoError(t, err)
		require.Equal(t, to == "公开", settings.NeedsReview)
		if to == "仍保密" {
			require.EqualValues(t, 1, settings.Version)
		}
	}
}

func TestBrokenRulesBlockOnlyReview(t *testing.T) {
	db, owner, _ := dailyFixture(t)
	ctx, now := t.Context(), time.Now()
	card, err := db.CreateMemo(ctx, &store.Memo{UID: "card", CreatorID: owner, CreatedTs: 1, Visibility: store.Private})
	require.NoError(t, err)
	_, err = Daily(ctx, db, owner, now, "", "", 0)
	require.NoError(t, err)
	_, err = db.GetDriver().GetDB().ExecContext(ctx, "INSERT INTO user_setting (user_id,key,value) VALUES(?, 'DAILY_REVIEW','{}')", owner)
	require.NoError(t, err)
	_, err = Daily(ctx, db, owner, now, "", "", 0)
	require.ErrorIs(t, err, store.ErrReviewPrivacy)
	require.NoError(t, db.UpdateMemo(ctx, &store.UpdateMemo{ID: card.ID, Payload: &storepb.MemoPayload{Tags: []string{"更改"}}}))
	_, err = db.ApplyMemoTrash(ctx, &store.MemoTrashMutation{MemoID: card.ID, ActorUserID: owner, Action: store.MemoTrashMove, NowTs: now.Unix()})
	require.NoError(t, err)
}
