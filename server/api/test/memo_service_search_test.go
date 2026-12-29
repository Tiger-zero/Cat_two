package test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	apipb "github.com/usememos/memos/proto/gen/api"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

func TestListMemosStructuredSearch(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()
	user, err := ts.CreateRegularUser(t.Context(), "search-owner")
	require.NoError(t, err)
	ctx := ts.CreateUserContext(t.Context(), user.ID)
	other, err := ts.CreateRegularUser(t.Context(), "search-other")
	require.NoError(t, err)
	const literal = `报价 20%_\") || true || ("`
	start := time.Date(2024, 2, 28, 16, 0, 0, 0, time.UTC)
	for _, row := range []struct {
		uid    string
		owner  int32
		offset int
		tags   []string
	}{
		{"work", user.ID, 0, []string{"工作/文档", "合同", "欧洲", "收件"}},
		{"read", user.ID, 86399, []string{"阅读", "合同", "欧洲/法国"}},
		{"other", other.ID, 0, []string{"工作", "合同", "欧洲"}},
		{"excluded", user.ID, 0, []string{"工作", "合同", "欧洲", "旧/资料"}},
		{"excluded2", user.ID, 0, []string{"阅读", "合同", "欧洲", "作废"}},
		{"separate", user.ID, 0, []string{"工作室", "合同", "欧洲"}},
		{"missing", user.ID, 0, []string{"工作", "合同"}},
		{"late", user.ID, 86400, []string{"工作", "合同", "欧洲"}},
		{"early", user.ID, -1, []string{"工作", "合同", "欧洲"}},
	} {
		_, err := ts.Store.CreateMemo(ctx, &store.Memo{
			UID: row.uid, CreatorID: row.owner, CreatedTs: start.Unix() + int64(row.offset),
			Content: "项目 " + literal, Visibility: store.Private, Payload: &storepb.MemoPayload{Tags: row.tags},
		})
		require.NoError(t, err)
	}
	req := &apipb.ListMemosRequest{
		PageSize: 1, OrderBy: "create_time asc", Filter: "pinned || true",
		Search: &apipb.MemoSearch{
			Keywords: []string{literal, "项目"}, AllTags: []string{"合同", "欧洲"},
			IncludeAny: []string{"工作", "阅读"}, ExcludeAny: []string{"作废", "旧"},
			StartDate: "2024-02-29", EndDate: "2024-02-29",
			HasTags: new(true), HasImage: new(false), HasAttachments: new(false), Pinned: new(false),
		},
	}
	for _, name := range []string{"memos/work", "memos/read"} {
		page, err := ts.Service.ListMemos(ctx, req)
		require.NoError(t, err)
		require.Len(t, page.Memos, 1)
		require.Equal(t, name, page.Memos[0].Name)
		req.PageToken = page.NextPageToken
	}
	require.Empty(t, req.PageToken)
	req.Search.Keywords[1] = "不存在"
	page, err := ts.Service.ListMemos(ctx, req)
	require.NoError(t, err)
	require.Empty(t, page.Memos)

	// The limit is in code points, including the generated CEL, not UTF-8 bytes.
	keyword := strings.Repeat("阅", 8192-len(`content.contains("")`))
	_, err = ts.Service.ListMemos(ctx, &apipb.ListMemosRequest{Search: &apipb.MemoSearch{Keywords: []string{keyword}}})
	require.NoError(t, err)

	for _, invalid := range []*apipb.ListMemosRequest{
		{Search: &apipb.MemoSearch{Keywords: []string{keyword + "界"}}},
		{Search: &apipb.MemoSearch{StartDate: "2025-02-29"}},
		{Search: &apipb.MemoSearch{EndDate: "2024-01-01", StartDate: "2024-01-02"}},
		{Search: &apipb.MemoSearch{CreationChannel: "not-a-channel"}},
		{Search: &apipb.MemoSearch{AllTags: []string{""}}},
		{Search: req.Search, Filter: "true) || (false"},
		{Search: req.Search, Filter: "true" + strings.Repeat(" ", 8100)},
		{Search: &apipb.MemoSearch{IncludeAny: []string{strings.Repeat("标签", 2200)}}},
	} {
		_, err := ts.Service.ListMemos(ctx, invalid)
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	}
}
