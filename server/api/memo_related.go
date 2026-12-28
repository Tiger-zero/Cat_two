package api

import (
	"context"
	"errors"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/usememos/memos/core/review"
	apipb "github.com/usememos/memos/proto/gen/api"
)

// ListRelatedMemos projects only the authorized candidates, without expanding
// attachments, outgoing links, or the review day's progress.
func (s *APIService) ListRelatedMemos(ctx context.Context, req *apipb.ListRelatedMemosRequest) (*apipb.ListRelatedMemosResponse, error) {
	owner, err := browserUserID(ctx)
	if err != nil {
		return nil, err
	}
	uid, err := ExtractMemoUIDFromName(req.GetParent())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid memo name")
	}
	items, err := review.Related(ctx, s.Store, owner, uid, req.HideSharedTags)
	switch {
	case errors.Is(err, review.ErrUnavailable):
		return nil, status.Error(codes.NotFound, "memo unavailable")
	case errors.Is(err, review.ErrPrivacy):
		return nil, status.Error(codes.FailedPrecondition, "check privacy settings")
	case err != nil:
		return nil, status.Error(codes.Internal, "failed to find related memos")
	}
	resp := &apipb.ListRelatedMemosResponse{}
	for _, item := range items {
		snippet, err := s.getMemoContentSnippet(item.ContentPreview)
		if err != nil {
			return nil, status.Error(codes.Internal, "failed to build related memo preview")
		}
		resp.Memos = append(resp.Memos, &apipb.RelatedMemo{
			Name: buildMemoName(item.UID), Snippet: snippet, CreateTime: timestamppb.New(time.Unix(item.CreatedTs, 0)),
			Reason: apipb.RelatedMemo_Reason(item.Reason), SharedTags: item.SharedTags,
		})
	}
	return resp, nil
}
