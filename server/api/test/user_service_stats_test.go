package test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	apipb "github.com/usememos/memos/proto/gen/api"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

func TestGetUserStats_TagCount(t *testing.T) {
	ctx := context.Background()

	// Create test service
	ts := NewTestService(t)
	defer ts.Cleanup()

	// Create a test host user
	user, err := ts.CreateHostUser(ctx, "test-user")
	require.NoError(t, err)

	// Create user context for authentication
	userCtx := ts.CreateUserContext(ctx, user.ID)

	// Create a memo with a single tag
	memo, err := ts.Store.CreateMemo(ctx, &store.Memo{
		UID:        "test-memo-1",
		CreatorID:  user.ID,
		Content:    "This is a test memo with #test tag",
		Visibility: store.Public,
		Payload: &storepb.MemoPayload{
			Tags: []string{"test", "test"},
		},
	})
	require.NoError(t, err)
	require.NotNil(t, memo)

	// Test GetUserStats
	userName := fmt.Sprintf("users/%s", user.Username)
	response, err := ts.Service.GetUserStats(userCtx, &apipb.GetUserStatsRequest{
		Name: userName,
	})
	require.NoError(t, err)
	require.NotNil(t, response)
	require.Equal(t, fmt.Sprintf("users/%s/stats", user.Username), response.Name)

	// A memo contributes at most once to an exact tag count, even if its payload
	// accidentally contains the same derived membership more than once.
	require.Contains(t, response.TagCounts, "test")
	require.Equal(t, int32(1), response.TagCounts["test"], "Tag count should be 1 for a single occurrence")

	// Create another memo with the same tag
	memo2, err := ts.Store.CreateMemo(ctx, &store.Memo{
		UID:        "test-memo-2",
		CreatorID:  user.ID,
		Content:    "Another memo with #test tag",
		Visibility: store.Public,
		Payload: &storepb.MemoPayload{
			Tags: []string{"test"},
		},
	})
	require.NoError(t, err)
	require.NotNil(t, memo2)

	// Test GetUserStats again
	response2, err := ts.Service.GetUserStats(userCtx, &apipb.GetUserStatsRequest{
		Name: userName,
	})
	require.NoError(t, err)
	require.NotNil(t, response2)

	// Check that the tag count is exactly 2, not 3
	require.Contains(t, response2.TagCounts, "test")
	require.Equal(t, int32(2), response2.TagCounts["test"], "Tag count should be 2 for two occurrences")

	// Test with a new unique tag
	memo3, err := ts.Store.CreateMemo(ctx, &store.Memo{
		UID:        "test-memo-3",
		CreatorID:  user.ID,
		Content:    "Memo with #unique tag",
		Visibility: store.Public,
		Payload: &storepb.MemoPayload{
			Tags: []string{"unique"},
		},
	})
	require.NoError(t, err)
	require.NotNil(t, memo3)

	// Test GetUserStats for the new tag
	response3, err := ts.Service.GetUserStats(userCtx, &apipb.GetUserStatsRequest{
		Name: userName,
	})
	require.NoError(t, err)
	require.NotNil(t, response3)

	// Check that the unique tag count is exactly 1
	require.Contains(t, response3.TagCounts, "unique")
	require.Equal(t, int32(1), response3.TagCounts["unique"], "New tag count should be 1 for first occurrence")

	// The original test tag should still be 2
	require.Contains(t, response3.TagCounts, "test")
	require.Equal(t, int32(2), response3.TagCounts["test"], "Original tag count should remain 2")

	_, err = ts.Service.GetUserStats(userCtx, &apipb.GetUserStatsRequest{
		Name: "users/1",
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "user not found")
}

func TestGetUserStats_TagCountPreservesExactIdentity(t *testing.T) {
	ctx := context.Background()
	ts := NewTestService(t)
	defer ts.Cleanup()
	const (
		composedTag   = "caf\u00e9"
		decomposedTag = "cafe\u0301"
	)

	user, err := ts.CreateHostUser(ctx, "exact-tag-stats-user")
	require.NoError(t, err)
	userCtx := ts.CreateUserContext(ctx, user.ID)

	_, err = ts.Store.CreateMemo(ctx, &store.Memo{
		UID:        "exact-tag-stats-memo",
		CreatorID:  user.ID,
		Content:    "Exact tag membership fixture",
		Visibility: store.Public,
		Payload: &storepb.MemoPayload{
			Tags: []string{"book", "book/fiction", "book", "Work", "work", composedTag, decomposedTag},
		},
	})
	require.NoError(t, err)
	_, err = ts.Store.CreateMemo(ctx, &store.Memo{
		UID:        "legacy-tag-stats-memo",
		CreatorID:  user.ID,
		Content:    "Only child paths present in the old payload",
		Visibility: store.Public,
		Payload: &storepb.MemoPayload{
			Tags: []string{"book/history/local", "book/biography"},
		},
	})
	require.NoError(t, err)

	response, err := ts.Service.GetUserStats(userCtx, &apipb.GetUserStatsRequest{
		Name: fmt.Sprintf("users/%s", user.Username),
	})
	require.NoError(t, err)
	want := map[string]int32{
		"book":               2,
		"book/fiction":       1,
		"book/history":       1,
		"book/history/local": 1,
		"book/biography":     1,
		"Work":               1,
		"work":               1,
		composedTag:          1,
		decomposedTag:        1,
	}
	require.Equal(t, want, response.TagCounts)

	rules, err := ts.Service.GetUserStats(userCtx, &apipb.GetUserStatsRequest{
		Name: "users/" + user.Username, View: apipb.GetUserStatsRequest_TAG_RULES,
		TagRules: []*apipb.GetUserStatsRequest_TagRule{
			{Key: "overlap", Paths: []string{"book", "book/fiction", "Work", "Work"}},
			{Key: "ancestor", Paths: []string{"book/history", "book/biography"}},
			{Key: "literal", Paths: []string{"boo", "work.*"}},
			{Key: "prefix", Prefix: new("book/fi")},
			{Key: "any", Prefix: new("")},
		},
	})
	require.NoError(t, err)
	require.Equal(t, map[string]int32{"overlap": 2, "ancestor": 1, "literal": 0, "prefix": 1, "any": 2}, rules.RuleCounts)
	require.Empty(t, rules.TagCounts)
	require.Nil(t, rules.DailyActivity)
	require.Nil(t, rules.MemoTypeStats)
	require.Nil(t, rules.AttachmentStorageBytes)
}

func TestGetUserStats_MemoUpdatedTimestamps(t *testing.T) {
	ctx := context.Background()

	ts := NewTestService(t)
	defer ts.Cleanup()

	user, err := ts.CreateHostUser(ctx, "ts-user")
	require.NoError(t, err)
	userCtx := ts.CreateUserContext(ctx, user.ID)

	memo, err := ts.Store.CreateMemo(ctx, &store.Memo{
		UID:        "ts-memo-1",
		CreatorID:  user.ID,
		Content:    "first content",
		Visibility: store.Public,
	})
	require.NoError(t, err)
	require.NotNil(t, memo)

	// SQLite UpdateMemo only sets fields explicitly passed (created_ts default
	// fires on INSERT only). So bump updated_ts explicitly to simulate an edit
	// happening after creation.
	newContent := "second content"
	newUpdatedTs := memo.UpdatedTs + 100
	require.NoError(t, ts.Store.UpdateMemo(ctx, &store.UpdateMemo{
		ID:        memo.ID,
		Content:   &newContent,
		UpdatedTs: &newUpdatedTs,
	}))

	userName := fmt.Sprintf("users/%s", user.Username)
	resp, err := ts.Service.GetUserStats(userCtx, &apipb.GetUserStatsRequest{Name: userName})
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.Nil(t, resp.DailyActivity)

	require.Len(t, resp.MemoCreatedTimestamps, 1, "should have one created timestamp")
	require.Len(t, resp.MemoUpdatedTimestamps, 1, "should have one updated timestamp")

	require.Equal(t, memo.CreatedTs, resp.MemoCreatedTimestamps[0].AsTime().Unix())
	require.Equal(t, newUpdatedTs, resp.MemoUpdatedTimestamps[0].AsTime().Unix())
	require.Greater(
		t,
		resp.MemoUpdatedTimestamps[0].AsTime().Unix(),
		resp.MemoCreatedTimestamps[0].AsTime().Unix(),
		"updated_ts should be after created_ts after an edit",
	)
}

func TestGetUserStats_DailyActivity(t *testing.T) {
	ctx := context.Background()
	ts := NewTestService(t)
	defer ts.Cleanup()

	user, err := ts.CreateHostUser(ctx, "daily-stats-user")
	require.NoError(t, err)
	userCtx := ts.CreateUserContext(ctx, user.ID)
	request := &apipb.GetUserStatsRequest{Name: "users/" + user.Username, ActivityByDay: true}

	empty, err := ts.Service.GetUserStats(userCtx, request)
	require.NoError(t, err)
	require.NotNil(t, empty.DailyActivity)
	require.Empty(t, empty.DailyActivity.CreatedCounts)
	require.Empty(t, empty.DailyActivity.UpdatedCounts)

	// Shanghai midnight is 16:00 UTC on the preceding date.
	midnight := time.Date(2026, time.May, 1, 16, 0, 0, 0, time.UTC)
	for index, created := range []time.Time{midnight.Add(-time.Second), midnight, midnight.Add(time.Minute), midnight.AddDate(0, 0, 1)} {
		memo, err := ts.Store.CreateMemo(ctx, &store.Memo{
			UID:        fmt.Sprintf("daily-stats-memo-%d", index),
			CreatorID:  user.ID,
			Visibility: store.Private,
			CreatedTs:  created.Unix(),
			UpdatedTs:  midnight.AddDate(0, 0, 2).Unix(),
			Payload:    &storepb.MemoPayload{Tags: []string{"work/project"}},
		})
		require.NoError(t, err)
		if index == 3 {
			_, err := ts.Service.DeleteMemo(userCtx, &apipb.DeleteMemoRequest{Name: "memos/" + memo.UID})
			require.NoError(t, err)
		}
	}

	stats, err := ts.Service.GetUserStats(userCtx, request)
	require.NoError(t, err)
	require.NotNil(t, stats.DailyActivity)
	require.EqualValues(t, 3, stats.TotalMemoCount)
	require.Equal(t, map[string]int32{"work": 3, "work/project": 3}, stats.TagCounts)
	require.Equal(t, map[string]int32{"2026-05-01": 1, "2026-05-02": 2}, stats.DailyActivity.CreatedCounts)
	require.Equal(t, map[string]int32{"2026-05-04": 3}, stats.DailyActivity.UpdatedCounts)
	require.Empty(t, stats.MemoCreatedTimestamps)
	require.Empty(t, stats.MemoUpdatedTimestamps)

	_, err = ts.Store.CreateMemo(ctx, &store.Memo{UID: "untagged", CreatorID: user.ID, Visibility: store.Private, CreatedTs: midnight.Unix()})
	require.NoError(t, err)
	overview, err := ts.Service.GetUserStats(userCtx, &apipb.GetUserStatsRequest{Name: request.Name, View: apipb.GetUserStatsRequest_OVERVIEW})
	require.NoError(t, err)
	require.Equal(t, stats.Name, overview.Name)
	require.EqualValues(t, 4, overview.TotalMemoCount)
	require.Equal(t, stats.TagCounts, overview.TagCounts)
	require.NotNil(t, overview.DailyActivity)
	require.Equal(t, map[string]int32{"2026-05-01": 1, "2026-05-02": 3}, overview.DailyActivity.CreatedCounts)
	require.Empty(t, overview.DailyActivity.UpdatedCounts)
	require.Empty(t, overview.MemoCreatedTimestamps)
	require.Nil(t, overview.MemoTypeStats)
	require.Nil(t, overview.AttachmentStorageBytes)
}

func TestGetUserStats_PinnedMemoUsesCanonicalResourceName(t *testing.T) {
	ctx := context.Background()
	ts := NewTestService(t)
	defer ts.Cleanup()

	user, err := ts.CreateHostUser(ctx, "pinned-stats-user")
	require.NoError(t, err)
	userCtx := ts.CreateUserContext(ctx, user.ID)
	memo, err := ts.Store.CreateMemo(ctx, &store.Memo{
		UID:        "pinned-stats-memo",
		CreatorID:  user.ID,
		Content:    "pinned",
		Visibility: store.Public,
	})
	require.NoError(t, err)
	pinned := true
	require.NoError(t, ts.Store.UpdateMemo(ctx, &store.UpdateMemo{ID: memo.ID, Pinned: &pinned}))

	resp, err := ts.Service.GetUserStats(userCtx, &apipb.GetUserStatsRequest{Name: fmt.Sprintf("users/%s", user.Username)})
	require.NoError(t, err)
	require.Equal(t, []string{"memos/pinned-stats-memo"}, resp.PinnedMemos)
}

func TestGetUserStats_FilterExcludesPrivateMemos(t *testing.T) {
	ctx := context.Background()

	ts := NewTestService(t)
	defer ts.Cleanup()

	user, err := ts.CreateHostUser(ctx, "stats-filter-user")
	require.NoError(t, err)
	userCtx := ts.CreateUserContext(ctx, user.ID)

	_, err = ts.Store.CreateMemo(ctx, &store.Memo{
		UID:        "stats-filter-public",
		CreatorID:  user.ID,
		Content:    "public memo",
		Visibility: store.Public,
		Payload:    &storepb.MemoPayload{Tags: []string{"public", "public"}},
	})
	require.NoError(t, err)
	_, err = ts.Store.CreateMemo(ctx, &store.Memo{
		UID:        "stats-filter-private",
		CreatorID:  user.ID,
		Content:    "private memo",
		Visibility: store.Private,
		Payload:    &storepb.MemoPayload{Tags: []string{"private", "private"}},
	})
	require.NoError(t, err)

	unfilteredResp, err := ts.Service.GetUserStats(userCtx, &apipb.GetUserStatsRequest{Name: "users/stats-filter-user"})
	require.NoError(t, err)
	require.Equal(t, int32(1), unfilteredResp.TagCounts["public"])
	require.Equal(t, int32(1), unfilteredResp.TagCounts["private"])

	filteredResp, err := ts.Service.GetUserStats(userCtx, &apipb.GetUserStatsRequest{
		Name:   "users/stats-filter-user",
		Filter: `visibility in ["PUBLIC", "PROTECTED"]`,
	})
	require.NoError(t, err)
	require.Equal(t, int32(1), filteredResp.TagCounts["public"])
	require.NotContains(t, filteredResp.TagCounts, "private")
}

func TestUserStatsRequireMemoOwnerToRevealCounts(t *testing.T) {
	ctx := t.Context()
	ts := NewTestService(t)
	defer ts.Cleanup()

	owner, err := ts.CreateHostUser(ctx, "stats-owner")
	require.NoError(t, err)
	ownerCtx := ts.CreateUserContext(ctx, owner.ID)
	for _, tag := range []string{"work", "ideas"} {
		_, err := ts.Service.CreateMemo(ownerCtx, &apipb.CreateMemoRequest{
			Memo: &apipb.Memo{Content: "Private #" + tag, Visibility: apipb.Visibility_PRIVATE},
		})
		require.NoError(t, err)
	}
	request := &apipb.GetUserStatsRequest{Name: "users/" + owner.Username}
	owned, err := ts.Service.GetUserStats(ownerCtx, request)
	require.NoError(t, err)
	require.Equal(t, int32(2), owned.TotalMemoCount)
	require.Equal(t, map[string]int32{"work": 1, "ideas": 1}, owned.TagCounts)

	anonymous, err := ts.Service.GetUserStats(ctx, request)
	require.NoError(t, err)
	require.Zero(t, anonymous.TotalMemoCount)
	require.Empty(t, anonymous.TagCounts)
}

func TestGetUserStats_AttachmentStorage(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()
	ctx := context.Background()
	owner, err := ts.CreateRegularUser(ctx, "storage_owner")
	require.NoError(t, err)
	other, err := ts.CreateRegularUser(ctx, "storage_other")
	require.NoError(t, err)
	ownerCtx := ts.CreateUserContext(ctx, owner.ID)
	request := &apipb.GetUserStatsRequest{Name: "users/" + owner.Username}

	stats, err := ts.Service.GetUserStats(ownerCtx, request)
	require.NoError(t, err)
	require.NotNil(t, stats.AttachmentStorageBytes)
	require.Zero(t, *stats.AttachmentStorageBytes)

	attachment := createTestImageAttachment(ownerCtx, t, ts, "owner.png")
	createTestImageAttachment(ts.CreateUserContext(ctx, other.ID), t, ts, "other.png")

	// Memo filtering must not turn account storage into a partial total.
	stats, err = ts.Service.GetUserStats(ownerCtx, &apipb.GetUserStatsRequest{Name: request.Name, Filter: `content.contains("no matches")`})
	require.NoError(t, err)
	require.Zero(t, stats.TotalMemoCount)
	require.NotNil(t, stats.AttachmentStorageBytes)
	require.Equal(t, attachment.Size, *stats.AttachmentStorageBytes)

	storage, err := ts.Service.GetUserStats(ownerCtx, &apipb.GetUserStatsRequest{Name: request.Name, View: apipb.GetUserStatsRequest_STORAGE})
	require.NoError(t, err)
	require.Equal(t, attachment.Size, *storage.AttachmentStorageBytes)
	require.Nil(t, storage.MemoTypeStats)

	for _, viewerCtx := range []context.Context{ctx, ts.CreateUserContext(ctx, other.ID)} {
		for _, view := range []apipb.GetUserStatsRequest_View{apipb.GetUserStatsRequest_STORAGE, apipb.GetUserStatsRequest_OVERVIEW, apipb.GetUserStatsRequest_TAG_RULES} {
			private, err := ts.Service.GetUserStats(viewerCtx, &apipb.GetUserStatsRequest{Name: request.Name, View: view})
			require.Error(t, err)
			require.Nil(t, private)
		}
		stats, err = ts.Service.GetUserStats(viewerCtx, request)
		require.NoError(t, err)
		require.Nil(t, stats.AttachmentStorageBytes, "private storage totals must not appear in public user stats")
	}

	_, err = ts.Service.DeleteAttachment(ownerCtx, &apipb.DeleteAttachmentRequest{Name: attachment.Name})
	require.NoError(t, err)
	stats, err = ts.Service.GetUserStats(ownerCtx, request)
	require.NoError(t, err)
	require.NotNil(t, stats.AttachmentStorageBytes)
	require.Zero(t, *stats.AttachmentStorageBytes)
}

func TestGetUserStats_InvalidViews(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()
	user, err := ts.CreateHostUser(t.Context(), "stats-invalid")
	require.NoError(t, err)
	ctx := ts.CreateUserContext(t.Context(), user.ID)
	const rules = apipb.GetUserStatsRequest_TAG_RULES
	type rule = apipb.GetUserStatsRequest_TagRule
	valid := &rule{Key: "one", Paths: []string{"book"}}
	for i, req := range []*apipb.GetUserStatsRequest{
		{View: 99},
		{View: apipb.GetUserStatsRequest_OVERVIEW, Filter: "pinned"},
		{View: apipb.GetUserStatsRequest_STORAGE, ActivityByDay: true},
		{TagRules: []*rule{valid}},
		{View: rules, TagRules: []*rule{valid, valid}},
		{View: rules, TagRules: []*rule{{Key: "one"}}},
		{View: rules, TagRules: []*rule{{Key: "one", Paths: []string{""}}}},
		{View: rules, TagRules: []*rule{{Key: "one", Paths: []string{"a"}, Prefix: new("a")}}},
		{View: rules, TagRules: make([]*rule, 129)},
		{View: rules, TagRules: []*rule{{Key: "one", Paths: make([]string, 8193)}}},
	} {
		req.Name = "users/" + user.Username
		_, err := ts.Service.GetUserStats(ctx, req)
		require.Equal(t, codes.InvalidArgument, status.Code(err), "case %d", i)
	}
}
