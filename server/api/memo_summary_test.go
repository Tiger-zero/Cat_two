package api

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	apipb "github.com/usememos/memos/proto/gen/api"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/server/auth"
	"github.com/usememos/memos/store"
)

func TestListMemoSummaries(t *testing.T) {
	s := newIntegrationService(t)
	owner := createSpaceTestUser(t.Context(), t, s, "owner", store.RoleUser)
	other := createSpaceTestUser(t.Context(), t, s, "other", store.RoleUser)
	ctx := auth.ApplyToContext(t.Context(), &auth.AuthResult{Claims: &auth.UserClaims{UserID: owner.ID, SessionID: "browser"}})
	add := func(uid string, user int32, ts int64, tag string) *store.Memo {
		t.Helper()
		m, err := s.Store.CreateMemo(ctx, &store.Memo{
			UID: uid, CreatorID: user, Visibility: store.Private, CreatedTs: ts, Content: "**项目** " + uid,
			Payload: &storepb.MemoPayload{Tags: []string{tag}},
		})
		require.NoError(t, err)
		return m
	}
	add("foreign", other.ID, 1, "work")
	// The first privacy-check batch has no visible results.
	for i := range 64 {
		add(fmt.Sprintf("blurred-%d", i), owner.ID, 1, "secret")
	}
	hidden := add("hidden", owner.ID, 2, "private/work")
	child := add("child", owner.ID, 3, "work")
	leaf := add("leaf", owner.ID, 4, "work")
	add("first", owner.ID, 5, "work")
	add("secret", owner.ID, 6, "secret")
	add("second", owner.ID, 7, "work")
	db := s.Store.GetDriver().GetDB()
	_, err := db.ExecContext(ctx, "INSERT INTO memo_relation (memo_id,related_memo_id,type) VALUES (?,?,'ANNOTATION'),(?,?,'ANNOTATION')",
		leaf.ID, child.ID, child.ID, hidden.ID)
	require.NoError(t, err)
	setBlur := func(pattern string) {
		t.Helper()
		_, err := s.Store.UpsertUserSetting(ctx, &storepb.UserSetting{
			UserId: owner.ID, Key: storepb.UserSetting_TAGS, Value: &storepb.UserSetting_Tags{
				Tags: &storepb.TagsUserSetting{Tags: map[string]*storepb.UserTagMetadata{
					"secret": {BlurContent: true}, "private/work": {}, pattern: {BlurContent: true},
				}},
			},
		})
		require.NoError(t, err)
	}
	setBlur("private/.*")
	req := &apipb.ListMemosRequest{
		View: apipb.ListMemosRequest_SUMMARY, PageSize: 1, OrderBy: "create_time asc",
		Filter: "pinned == false", Search: &apipb.MemoSearch{Keywords: []string{"项目"}},
	}
	_, err = s.ListMemos(t.Context(), req)
	require.Equal(t, codes.Unauthenticated, status.Code(err))
	_, err = s.ListMemos(userCtx(t.Context(), owner.ID), req)
	require.Equal(t, codes.Unauthenticated, status.Code(err))
	_, err = s.ListMCPMemos(ctx, req)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	for i, uid := range []string{"first", "second"} {
		page, err := s.ListMemos(ctx, req)
		require.NoError(t, err)
		require.Len(t, page.Memos, 1)
		want := &apipb.Memo{Name: buildMemoName(uid), Snippet: "项目 " + uid, CreateTime: timestamppb.New(time.Unix(int64(5+2*i), 0))}
		require.True(t, proto.Equal(want, page.Memos[0]), "unexpected summary: %v", page.Memos[0])
		require.Equal(t, i == 0, page.NextPageToken != "")
		req.PageToken = page.NextPageToken
	}
	req.Search.Keywords = []string{"missing"}
	page, err := s.ListMemos(ctx, req)
	require.NoError(t, err)
	require.Empty(t, page.Memos)
	req.Search = nil
	req.Filter = "pinned"
	page, err = s.ListMemos(ctx, req)
	require.NoError(t, err)
	require.Empty(t, page.Memos)
	req.Filter = ""
	setBlur("[")
	_, err = s.ListMemos(ctx, req)
	require.Equal(t, codes.FailedPrecondition, status.Code(err))
}

func TestMemoListViewCompatibility(t *testing.T) {
	s := newIntegrationService(t)
	owner := createSpaceTestUser(t.Context(), t, s, "author", store.RoleUser)
	ctx := auth.ApplyToContext(t.Context(), &auth.AuthResult{Claims: &auth.UserClaims{UserID: owner.ID, SessionID: "browser"}})
	content := strings.Repeat("笔记", 4096) + "末尾检索"
	_, err := s.Store.CreateMemo(ctx, &store.Memo{UID: "long", CreatorID: owner.ID, Visibility: store.Private, Content: content})
	require.NoError(t, err)
	req := &apipb.ListMemosRequest{Search: &apipb.MemoSearch{Keywords: []string{"末尾检索"}}}
	for _, view := range []apipb.ListMemosRequest_View{apipb.ListMemosRequest_VIEW_UNSPECIFIED, apipb.ListMemosRequest_FULL} {
		req.View = view
		page, err := s.ListMemos(ctx, req)
		require.NoError(t, err)
		require.Len(t, page.Memos, 1)
		require.Equal(t, content, page.Memos[0].Content)
	}
	req.View = apipb.ListMemosRequest_SUMMARY
	page, err := s.ListMemos(ctx, req)
	require.NoError(t, err)
	require.Len(t, page.Memos, 1)
	require.Empty(t, page.Memos[0].Content)
	require.NotEmpty(t, page.Memos[0].Snippet)
	require.Less(t, proto.Size(page), 300)
	req.View = 99
	_, err = s.ListMemos(ctx, req)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
}
