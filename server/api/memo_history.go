package api

import (
	"context"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/store"
)

func (s *APIService) historyParent(ctx context.Context, parent string) (*store.Memo, error) {
	owner, err := browserUserID(ctx)
	if err != nil {
		return nil, err
	}
	uid, err := ExtractMemoUIDFromName(parent)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid memo name")
	}
	memo, err := s.Store.GetMemo(ctx, &store.FindMemo{UID: &uid, Access: &store.MemoAccessScope{UserID: &owner}, ExcludeContent: true})
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to read memo")
	}
	if memo == nil {
		return nil, status.Error(codes.NotFound, "memo not found")
	}
	return memo, nil
}

func memoVersionInfo(v *store.MemoVersion) *apipb.MemoVersion {
	return &apipb.MemoVersion{Revision: v.Revision, SnapshotTime: timestamppb.New(time.Unix(v.SnapshotTs, 0))}
}

// ListMemoVersions pages through retained metadata without loading old bodies.
func (s *APIService) ListMemoVersions(ctx context.Context, req *apipb.ListMemoVersionsRequest) (*apipb.ListMemoVersionsResponse, error) {
	memo, err := s.historyParent(ctx, req.GetParent())
	if err != nil {
		return nil, err
	}
	if req.PageSize < 0 || req.BeforeRevision < 0 {
		return nil, status.Error(codes.InvalidArgument, "invalid history page")
	}
	limit := min(int(req.PageSize), 100)
	if limit == 0 {
		limit = 30
	}
	versions, err := s.Store.ListMemoVersions(ctx, memo.CreatorID, memo.ID, req.BeforeRevision, limit+1)
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to list memo versions")
	}
	resp := &apipb.ListMemoVersionsResponse{}
	if len(versions) > limit {
		versions = versions[:limit]
		resp.NextBeforeRevision = versions[limit-1].Revision
	}
	for _, v := range versions {
		resp.Versions = append(resp.Versions, memoVersionInfo(v))
	}
	return resp, nil
}

// GetMemoVersion reads Markdown only. UpdateMemo rechecks the revision and
// attachment bindings and local files when the author confirms a content-only restore.
func (s *APIService) GetMemoVersion(ctx context.Context, req *apipb.GetMemoVersionRequest) (*apipb.MemoVersion, error) {
	memo, err := s.historyParent(ctx, req.GetParent())
	if err != nil {
		return nil, err
	}
	if req.Revision <= 0 {
		return nil, status.Error(codes.InvalidArgument, "expected a positive revision")
	}
	v, err := s.Store.GetMemoVersion(ctx, memo.CreatorID, memo.ID, req.Revision)
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to read memo version")
	}
	if v == nil {
		return nil, status.Error(codes.NotFound, "memo version not found")
	}
	files, err := s.Store.ListAttachments(ctx, &store.FindAttachment{CreatorID: &memo.CreatorID, MemoID: &memo.ID})
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to check current attachments")
	}
	resp := memoVersionInfo(v)
	resp.Content = v.Content
	_, err = s.resolveMemoAttachmentReferences(v.Content, files, true)
	if err != nil && status.Code(err) != codes.InvalidArgument && status.Code(err) != codes.FailedPrecondition {
		return nil, err
	}
	resp.CanRestore = err == nil
	return resp, nil
}
