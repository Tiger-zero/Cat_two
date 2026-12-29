package api

import (
	"context"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/usememos/memos/core/memopayload"
	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/store"
)

func (s *APIService) listUsersByID(ctx context.Context, userIDs []int32) (map[int32]*store.User, error) {
	if len(userIDs) == 0 {
		return map[int32]*store.User{}, nil
	}

	uniqueUserIDs := make([]int32, 0, len(userIDs))
	seenUserIDs := make(map[int32]struct{}, len(userIDs))
	for _, userID := range userIDs {
		if _, seen := seenUserIDs[userID]; seen {
			continue
		}
		seenUserIDs[userID] = struct{}{}
		uniqueUserIDs = append(uniqueUserIDs, userID)
	}

	users, err := s.Store.ListUsers(ctx, &store.FindUser{IDList: uniqueUserIDs})
	if err != nil {
		return nil, err
	}

	usersByID := make(map[int32]*store.User, len(users))
	for _, user := range users {
		usersByID[user.ID] = user
	}
	return usersByID, nil
}

func (s *APIService) listUsernamesByID(ctx context.Context, userIDs []int32) (map[int32]string, error) {
	usersByID, err := s.listUsersByID(ctx, userIDs)
	if err != nil {
		return nil, err
	}

	usernamesByID := make(map[int32]string, len(usersByID))
	for _, user := range usersByID {
		usernamesByID[user.ID] = user.Username
	}
	return usernamesByID, nil
}

func (s *APIService) GetUserStats(ctx context.Context, request *apipb.GetUserStatsRequest) (*apipb.UserStats, error) {
	user, err := ResolveUserByName(ctx, s.Store, request.Name)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "invalid user name: %v", err)
	}
	if user == nil {
		return nil, status.Errorf(codes.NotFound, "user not found")
	}
	userID := user.ID

	accessScope, currentUser, err := s.resolveMemoAccessScope(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "%v", err)
	}

	if len(request.TagRules) != 0 && request.View != apipb.GetUserStatsRequest_TAG_RULES {
		return nil, status.Error(codes.InvalidArgument, "tag rules require the tag rules view")
	}
	owner := currentUser != nil && currentUser.ID == userID
	if request.View != apipb.GetUserStatsRequest_VIEW_UNSPECIFIED {
		if !owner {
			return nil, status.Error(codes.PermissionDenied, "statistics view requires the owner")
		}
		if request.Filter != "" || request.ActivityByDay {
			return nil, status.Error(codes.InvalidArgument, "use the default view for filters or activity_by_day")
		}
	}

	stats := &apipb.UserStats{Name: BuildUserName(user.Username) + "/stats"}
	switch request.View {
	case apipb.GetUserStatsRequest_OVERVIEW:
		stats.TagCounts = make(map[string]int32)
		stats.DailyActivity = &apipb.UserStats_DailyActivity{CreatedCounts: make(map[string]int32)}
		loc := store.ShanghaiLocation()
		err := s.Store.VisitActiveMemoStats(ctx, userID, func(created int64, tags []string) {
			stats.TotalMemoCount++
			stats.DailyActivity.CreatedCounts[time.Unix(created, 0).In(loc).Format(time.DateOnly)]++
			memopayload.CountTagBranches(stats.TagCounts, tags)
		})
		if err != nil {
			return nil, status.Error(codes.Internal, "failed to read memo statistics")
		}
		return stats, nil
	case apipb.GetUserStatsRequest_TAG_RULES:
		stats.RuleCounts, err = s.countTagRules(ctx, userID, request.TagRules)
		if err != nil {
			return nil, err
		}
		return stats, nil
	case apipb.GetUserStatsRequest_VIEW_UNSPECIFIED:
		find := &store.FindMemo{CreatorID: &userID, Access: accessScope, ExcludeComments: true, ExcludeContent: true}
		if request.Filter != "" {
			find.PreparedFilter, err = prepareMemoFilter(ctx, request.Filter)
			if err != nil {
				return nil, err
			}
		}
		if err := s.fillMemoStats(ctx, stats, find, request.ActivityByDay); err != nil {
			return nil, err
		}
	case apipb.GetUserStatsRequest_STORAGE:
		// Only the attachment total below is needed.
	default:
		return nil, status.Error(codes.InvalidArgument, "unknown statistics view")
	}
	if owner {
		size, err := s.Store.GetAttachmentStorageUsage(ctx, userID)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to get attachment storage usage: %v", err)
		}
		stats.AttachmentStorageBytes = &size
	}
	return stats, nil
}

// fillMemoStats preserves the complete legacy response, including optional CEL filters.
func (s *APIService) fillMemoStats(ctx context.Context, stats *apipb.UserStats, memoFind *store.FindMemo, byDay bool) error {
	stats.TagCounts = make(map[string]int32)
	stats.MemoTypeStats = &apipb.UserStats_MemoTypeStats{}
	loc := store.ShanghaiLocation()
	if byDay {
		stats.DailyActivity = &apipb.UserStats_DailyActivity{
			CreatedCounts: make(map[string]int32),
			UpdatedCounts: make(map[string]int32),
		}
	}

	limit := 1000
	offset := 0
	memoFind.Limit = &limit
	memoFind.Offset = &offset

	for {
		memos, err := s.Store.ListMemos(ctx, memoFind)
		if err != nil {
			return status.Errorf(codes.Internal, "failed to list memos: %v", err)
		}
		if len(memos) == 0 {
			break
		}

		stats.TotalMemoCount += int32(len(memos))

		for _, memo := range memos {
			createdAt, updatedAt := time.Unix(memo.CreatedTs, 0), time.Unix(memo.UpdatedTs, 0)
			if stats.DailyActivity != nil {
				stats.DailyActivity.CreatedCounts[createdAt.In(loc).Format(time.DateOnly)]++
				stats.DailyActivity.UpdatedCounts[updatedAt.In(loc).Format(time.DateOnly)]++
			} else {
				stats.MemoCreatedTimestamps = append(stats.MemoCreatedTimestamps, timestamppb.New(createdAt))
				stats.MemoUpdatedTimestamps = append(stats.MemoUpdatedTimestamps, timestamppb.New(updatedAt))
			}
			// Count different memo types based on content.
			if memo.Payload != nil {
				memopayload.CountTagBranches(stats.TagCounts, memo.Payload.Tags)
				if memo.Payload.Property != nil {
					if memo.Payload.Property.HasLink {
						stats.MemoTypeStats.LinkCount++
					}
					if memo.Payload.Property.HasCode {
						stats.MemoTypeStats.CodeCount++
					}
					if memo.Payload.Property.HasTaskList {
						stats.MemoTypeStats.TodoCount++
					}
					if memo.Payload.Property.HasIncompleteTasks {
						stats.MemoTypeStats.UndoCount++
					}
				}
			}
			if memo.Pinned {
				stats.PinnedMemos = append(stats.PinnedMemos, MemoNamePrefix+memo.UID)
			}
		}

		offset += limit
	}

	return nil
}

// countTagRules indexes the resolved branches once. Prefixes sharing a length
// need just one lookup per tag, even when they belong to different rules.
func (s *APIService) countTagRules(ctx context.Context, owner int32, rules []*apipb.GetUserStatsRequest_TagRule) (map[string]int32, error) {
	if len(rules) == 0 || len(rules) > 128 {
		return nil, status.Error(codes.InvalidArgument, "expected 1 to 128 tag rules")
	}
	counts := make(map[string]int32, len(rules))
	branches := make(map[string][]int)
	prefixes := make(map[string][]int)
	lengths := make(map[int]bool)
	remaining := 8192
	for i, rule := range rules {
		_, duplicate := counts[rule.GetKey()]
		if rule.GetKey() == "" || duplicate || (rule.Prefix != nil) == (len(rule.Paths) != 0) {
			return nil, status.Error(codes.InvalidArgument, "each rule requires a unique key and either paths or a prefix")
		}
		counts[rule.Key] = 0
		if rule.Prefix != nil {
			prefix := *rule.Prefix
			lengths[len(prefix)] = true
			prefixes[prefix] = append(prefixes[prefix], i)
			continue
		}
		remaining -= len(rule.Paths)
		if remaining < 0 {
			return nil, status.Error(codes.InvalidArgument, "maximum 8192 tag paths per request")
		}
		for _, path := range rule.Paths {
			if path == "" {
				return nil, status.Error(codes.InvalidArgument, "tag path must not be empty")
			}
			ids := branches[path]
			if len(ids) == 0 || ids[len(ids)-1] != i {
				branches[path] = append(ids, i)
			}
		}
	}

	// A memo can match many paths of one rule. Keep only the last memo
	// ordinal per rule rather than allocating a new set for every memo.
	var ordinal int
	seen := make([]int, len(rules))
	totals := make([]int32, len(rules))
	add := func(ids []int) {
		for _, id := range ids {
			if seen[id] != ordinal {
				seen[id] = ordinal
				totals[id]++
			}
		}
	}
	err := s.Store.VisitActiveMemoTags(ctx, owner, func(tags []string) {
		ordinal++
		if len(branches) > 0 {
			memopayload.VisitTagBranches(tags, func(path string) { add(branches[path]) })
		}
		for length := range lengths {
			for _, tag := range tags {
				if len(tag) >= length {
					add(prefixes[tag[:length]])
				}
			}
		}
	})
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to read memo tags")
	}
	for i, rule := range rules {
		counts[rule.Key] = totals[i]
	}
	return counts, nil
}
