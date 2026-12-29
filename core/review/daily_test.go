package review

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
	teststore "github.com/usememos/memos/store/test"
)

func dailyFixture(t *testing.T) (*store.Store, int32, time.Time) {
	t.Helper()
	db := teststore.NewTestingStore(t.Context(), t)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	owner, err := db.CreateUser(t.Context(), &store.User{Username: "owner", Role: store.RoleAdmin})
	require.NoError(t, err)
	return db, owner.ID, time.Date(2026, 12, 27, 15, 59, 0, 0, time.UTC)
}

func TestDailyExpiresWhileWaitingForConnection(t *testing.T) {
	db, owner, now := dailyFixture(t)
	pool := db.GetDriver().GetDB()
	pool.SetMaxOpenConns(1)
	conn, err := pool.Conn(t.Context())
	require.NoError(t, err)
	defer conn.Close()

	beforeMidnight := now.Add(time.Minute - 5*time.Millisecond)
	_, err = Daily(t.Context(), db, owner, beforeMidnight, "", "", 0)
	require.ErrorIs(t, err, ErrExpired)
	var count int
	require.NoError(t, conn.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM review_day").Scan(&count))
	require.Zero(t, count)
}

type reviewScanDriver struct {
	store.Driver
	scans   atomic.Int32
	started chan struct{}
}

func (d *reviewScanDriver) ListReviewMemos(ctx context.Context, owner int32) (map[int32]store.ReviewMemo, error) {
	if d.scans.Add(1) == 1 && d.started != nil {
		close(d.started)
		<-ctx.Done()
		return nil, context.Cause(ctx)
	}
	return d.Driver.ListReviewMemos(ctx, owner)
}

func TestDailyWaitingOpener(t *testing.T) {
	db, owner, now := dailyFixture(t)
	driver := &reviewScanDriver{Driver: db.GetDriver(), started: make(chan struct{})}
	instance := store.New(driver, nil)
	defer instance.Close()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		_, err := Daily(ctx, instance, owner, now, "", "", 0)
		done <- err
	}()
	defer cancel()
	<-driver.started

	// A second opener keeps its own deadline even when the first is blocked.
	_, err := Daily(t.Context(), instance, owner, now.Add(time.Minute-50*time.Millisecond), "", "", 0)
	require.ErrorIs(t, err, ErrExpired)
	require.EqualValues(t, 1, driver.scans.Load())

	// A new version need not wait for an obsolete scan, even for an empty batch.
	ctx, stop := context.WithTimeout(t.Context(), 3*time.Second)
	defer stop()
	_, err = instance.SaveReviewSettings(ctx, owner, now, 1, store.ReviewRule{Count: 4}, nil)
	require.NoError(t, err)
	day, err := Daily(ctx, instance, owner, now, "", "", 0)
	require.NoError(t, err)
	require.Empty(t, day.Items)
	require.EqualValues(t, 2, driver.scans.Load())
	cancel()
	require.ErrorIs(t, <-done, context.Canceled)
}

func TestConcurrentDailyReview(t *testing.T) {
	db, owner, now := dailyFixture(t)
	ctx := t.Context()
	for i := range 16 {
		_, err := db.CreateMemo(ctx, &store.Memo{UID: fmt.Sprintf("note-%d", i), CreatorID: owner, CreatedTs: now.Unix() - 86400, Visibility: store.Private})
		require.NoError(t, err)
	}
	driver := &reviewScanDriver{Driver: db.GetDriver()}
	db = store.New(driver, nil)
	defer db.Close()
	var group sync.WaitGroup
	var responses [6]*store.ReviewDay
	for i := range responses {
		group.Go(func() {
			day, err := Daily(ctx, db, owner, now, "", "", 0)
			if err != nil {
				t.Error(err)
			}
			responses[i] = day
		})
	}
	group.Wait()
	require.EqualValues(t, 1, driver.scans.Load())
	day := responses[0]
	require.NotNil(t, day)
	require.Equal(t, "2026-12-27", day.Day)
	require.Len(t, day.Items, 8)
	for _, other := range responses {
		require.NotNil(t, other)
		require.Equal(t, day.Items, other.Items)
	}
	uid := day.Items[0].UID
	for _, state := range []int32{1, 2} {
		group.Go(func() {
			if _, err := Daily(ctx, db, owner, now, day.Day, uid, state); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	again, err := Daily(ctx, db, owner, now, day.Day, uid, 1)
	require.NoError(t, err)
	require.False(t, again.Changed)
	require.Equal(t, int32(2), again.Items[0].State)
	replay, err := Daily(ctx, db, owner, now, day.Day, uid, 2)
	require.NoError(t, err)
	require.Equal(t, again.Version, replay.Version)
	_, err = Daily(ctx, db, owner, now.Add(time.Minute), day.Day, uid, 2)
	require.ErrorIs(t, err, ErrExpired)
	next, err := Daily(ctx, db, owner, now.Add(time.Minute), "", "", 0)
	require.NoError(t, err)
	require.Len(t, next.Items, 8)
	for _, entry := range next.Items {
		for _, previous := range day.Items {
			require.NotEqual(t, previous.UID, entry.UID)
		}
	}
}

func TestDailyEmptyAndRetention(t *testing.T) {
	db, owner, now := dailyFixture(t)
	ctx := t.Context()
	day, err := Daily(ctx, db, owner, now, "", "", 0)
	require.NoError(t, err)
	require.Empty(t, day.Items)
	_, err = db.CreateMemo(ctx, &store.Memo{UID: "imported", CreatorID: owner, CreatedTs: 1, Visibility: store.Private})
	require.NoError(t, err)
	day, err = Daily(ctx, db, owner, now, "", "", 0)
	require.NoError(t, err)
	require.Empty(t, day.Items)
	for _, offset := range []int{1, 31} {
		day, err = Daily(ctx, db, owner, now.AddDate(0, 0, offset), "", "", 0)
		require.NoError(t, err)
		require.Len(t, day.Items, 1)
	}
	for _, table := range []string{"review_day", "review_item"} {
		var count int
		require.NoError(t, db.GetDriver().GetDB().QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&count))
		require.Equal(t, 1, count)
	}
}

func TestDailyInvalidationSurvivesUndo(t *testing.T) {
	for _, change := range []string{"trash", "blur", "edit", "purge", "unsupported", "never"} {
		t.Run(change, func(t *testing.T) {
			db, owner, _ := dailyFixture(t)
			now := time.Now()
			ctx := t.Context()
			const tag = "private"
			root, err := db.CreateMemo(ctx, &store.Memo{UID: "root", CreatorID: owner, CreatedTs: 1, Visibility: store.Private, Payload: &storepb.MemoPayload{Tags: []string{tag}}})
			require.NoError(t, err)
			child := &store.Memo{UID: "child", CreatorID: owner, CreatedTs: 2, Visibility: store.Private}
			require.NoError(t, db.ApplyMemoMutation(ctx, &store.MemoMutation{MemoCreate: child, AnnotationTargetID: &root.ID}))
			_, err = db.CreateMemo(ctx, &store.Memo{UID: "safe", CreatorID: owner, CreatedTs: 1, Visibility: store.Private})
			require.NoError(t, err)
			setBlur := func(key string, blur bool) {
				t.Helper()
				_, err := db.UpsertUserSetting(ctx, &storepb.UserSetting{UserId: owner, Key: storepb.UserSetting_TAGS, Value: &storepb.UserSetting_Tags{Tags: &storepb.TagsUserSetting{Tags: map[string]*storepb.UserTagMetadata{key: {BlurContent: blur}}}}})
				require.NoError(t, err)
			}
			if change == "edit" {
				setBlur("secret", true)
			}
			day, err := Daily(ctx, db, owner, now, "", "", 0)
			require.NoError(t, err)
			require.Len(t, day.Items, 3)
			read, err := Daily(ctx, db, owner, now, day.Day, "root", 2)
			require.NoError(t, err)
			switch change {
			case "trash", "purge":
				action := store.MemoTrashRestore
				if change == "purge" {
					action = store.MemoTrashPurge
				}
				for _, step := range []store.MemoTrashAction{store.MemoTrashMove, action} {
					_, err := db.ApplyMemoTrash(ctx, &store.MemoTrashMutation{MemoID: root.ID, ActorUserID: owner, NowTs: now.Unix(), Action: step})
					require.NoError(t, err)
				}
			case "blur":
				setBlur(tag, true)
				setBlur(tag, false)
			case "never":
				updated, err := db.SaveReviewSettings(ctx, owner, now, 1, store.ReviewRule{Count: 8}, []string{tag})
				require.NoError(t, err)
				_, err = db.SaveReviewSettings(ctx, owner, now, updated.Version, updated.Current, nil)
				require.NoError(t, err)
			case "unsupported":
				setBlur("x{01}", true)
				setBlur("x{01}", false)
			case "edit":
				for _, key := range []string{"secret", tag} {
					require.NoError(t, db.UpdateMemo(ctx, &store.UpdateMemo{ID: root.ID, Payload: &storepb.MemoPayload{Tags: []string{key}}}))
				}
			default:
				t.Fatalf("unexpected change %s", change)
			}
			after, err := Daily(ctx, db, owner, now, day.Day, "child", 2)
			require.NoError(t, err)
			require.Greater(t, after.Version, read.Version)
			if change == "unsupported" {
				require.Empty(t, after.Items)
			} else {
				require.Equal(t, []store.ReviewEntry{{UID: "safe"}}, after.Items)
			}
			if change != "purge" {
				next, err := Daily(ctx, db, owner, now.Add(24*time.Hour), "", "", 0)
				require.NoError(t, err)
				require.Len(t, next.Items, 3)
			}
		})
	}
}

func TestDailyHardDeleteAdvancesVersion(t *testing.T) {
	db, owner, _ := dailyFixture(t)
	ctx := t.Context()
	now := time.Now()
	note, err := db.CreateMemo(ctx, &store.Memo{UID: "selected", CreatorID: owner, CreatedTs: 1, Visibility: store.Private})
	require.NoError(t, err)
	before, err := Daily(ctx, db, owner, now, "", "", 0)
	require.NoError(t, err)
	require.Len(t, before.Items, 1)
	require.NoError(t, db.DeleteMemo(ctx, &store.DeleteMemo{ID: note.ID}))
	after, err := Daily(ctx, db, owner, now, "", "", 0)
	require.NoError(t, err)
	require.Empty(t, after.Items)
	require.Greater(t, after.Version, before.Version)
}
