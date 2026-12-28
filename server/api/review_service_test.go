package api

import (
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/proto/gen/api/apiconnect"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/server/auth"
	"github.com/usememos/memos/store"
)

func TestReviewBrowserSession(t *testing.T) {
	ctx := t.Context()
	s := newIntegrationService(t)
	user := createSpaceTestUser(ctx, t, s, "reader", store.RoleUser)
	// A user-only context, as used by other transports, is not a browser session.
	_, err := s.GetOrCreateDailyReview(userCtx(ctx, user.ID), &apipb.GetOrCreateDailyReviewRequest{})
	require.Equal(t, codes.Unauthenticated, status.Code(err))

	server := httptest.NewServer(s.NewHandler())
	defer server.Close()
	client := apiconnect.NewReviewServiceClient(server.Client(), server.URL)
	req := connect.NewRequest(&apipb.GetOrCreateDailyReviewRequest{})
	_, err = client.GetOrCreateDailyReview(ctx, req)
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	_, err = client.GetReviewItem(ctx, connect.NewRequest(&apipb.GetReviewItemRequest{}))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	_, err = client.SetReviewState(ctx, connect.NewRequest(&apipb.SetReviewStateRequest{}))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))

	session := &storepb.RefreshTokensUserSetting_RefreshToken{
		TokenId: "credential", SessionId: "review-browser", CreatedAt: timestamppb.Now(),
	}
	require.NoError(t, s.Store.AddUserRefreshToken(ctx, user.ID, session))
	token, _, err := auth.GenerateSessionAccessToken(user, session.SessionId, "", []byte(s.Secret))
	require.NoError(t, err)
	req.Header().Set("Authorization", "Bearer "+token)
	resp, err := client.GetOrCreateDailyReview(ctx, req)
	require.NoError(t, err)
	require.Contains(t, resp.Header().Get("Cache-Control"), "no-store")
	require.Empty(t, resp.Msg.Items)
	_, deadline, err := s.Store.IsUserSessionActive(ctx, user.ID, session.SessionId)
	require.NoError(t, err)
	require.True(t, store.UserSessionIdleExpiresAt(session).Equal(deadline))
	require.NoError(t, s.Store.RemoveUserRefreshToken(ctx, user.ID, session.TokenId))
	_, err = client.GetOrCreateDailyReview(ctx, req)
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
}

func TestDailyReviewProjectsOnlyEligibleLocalContent(t *testing.T) {
	s := newIntegrationService(t)
	owner := createSpaceTestUser(t.Context(), t, s, "review-owner", store.RoleUser)
	ctx := auth.ApplyToContext(t.Context(), &auth.AuthResult{Claims: &auth.UserClaims{UserID: owner.ID, SessionID: "browser"}})
	memo, err := s.Store.CreateMemo(ctx, &store.Memo{
		UID: "visible", CreatorID: owner.ID, Visibility: store.Private, CreatedTs: 1, Content: "Read me #work",
		Payload: &storepb.MemoPayload{Tags: []string{"work"}},
	})
	require.NoError(t, err)
	other, err := s.Store.CreateMemo(ctx, &store.Memo{
		UID: "hidden", CreatorID: owner.ID, Visibility: store.Private, CreatedTs: 1, Content: "never project #private/work",
		Payload: &storepb.MemoPayload{Tags: []string{"private/work"}},
	})
	require.NoError(t, err)
	_, err = s.Store.UpsertUserSetting(ctx, &storepb.UserSetting{
		UserId: owner.ID, Key: storepb.UserSetting_TAGS, Value: &storepb.UserSetting_Tags{
			Tags: &storepb.TagsUserSetting{Tags: map[string]*storepb.UserTagMetadata{
				"private/work": {}, "private/.*": {BlurContent: true},
			}},
		},
	})
	require.NoError(t, err)
	_, err = s.Store.UpsertMemoRelation(ctx, &store.MemoRelation{MemoID: memo.ID, RelatedMemoID: other.ID, Type: store.MemoRelationReference})
	require.NoError(t, err)
	for uid, kind := range map[string]storepb.AttachmentStorageType{
		"photo": storepb.AttachmentStorageType_LOCAL, "remote": storepb.AttachmentStorageType_EXTERNAL,
	} {
		_, err = s.Store.CreateAttachment(ctx, &store.Attachment{
			UID: uid, CreatorID: owner.ID, MemoID: &memo.ID, Filename: uid + ".png", Type: "image/png", StorageType: kind,
		})
		require.NoError(t, err)
	}

	day, err := s.GetOrCreateDailyReview(ctx, &apipb.GetOrCreateDailyReviewRequest{})
	require.NoError(t, err)
	require.EqualValues(t, 1, day.TotalCount)
	peer := createSpaceTestUser(t.Context(), t, s, "review-peer", store.RoleUser)
	peerCtx := auth.ApplyToContext(t.Context(), &auth.AuthResult{Claims: &auth.UserClaims{UserID: peer.ID, SessionID: "peer"}})
	_, err = s.GetOrCreateDailyReview(peerCtx, &apipb.GetOrCreateDailyReviewRequest{})
	require.NoError(t, err)
	foreign, err := s.GetReviewItem(peerCtx, &apipb.GetReviewItemRequest{Day: day.Day, Memo: buildMemoName(memo.UID)})
	require.NoError(t, err)
	require.Nil(t, foreign.Memo)
	require.Empty(t, foreign.Review.Items)

	request := &apipb.GetReviewItemRequest{Day: day.Day, Memo: buildMemoName(other.UID)}
	item, err := s.GetReviewItem(ctx, request)
	require.NoError(t, err)
	require.Nil(t, item.Memo)
	request.Memo = buildMemoName(memo.UID)
	item, err = s.GetReviewItem(ctx, request)
	require.NoError(t, err)
	require.Equal(t, memo.Content, item.GetMemo().GetContent())
	require.Empty(t, item.Memo.Relations)
	require.Empty(t, item.Memo.Tags)
	require.Len(t, item.Memo.Attachments, 1)
	require.Equal(t, "attachments/photo", item.Memo.Attachments[0].Name)

	client := s.SSEHub.Subscribe()
	defer s.SSEHub.Unsubscribe(client)
	state := &apipb.SetReviewStateRequest{Day: day.Day, Memo: request.Memo}
	_, err = s.SetReviewState(ctx, state)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	state.State = apipb.ReviewState_REVIEW_STATE_READ
	progress, err := s.SetReviewState(ctx, state)
	require.NoError(t, err)
	require.EqualValues(t, 1, progress.ProcessedCount)
	require.Greater(t, progress.Version, day.Version)
	require.Equal(t, "data: {\"type\":\"review.changed\"}\n\n", string(mustReceive(t, client.events, time.Second)))
	state.State = apipb.ReviewState_REVIEW_STATE_SKIPPED
	replayed, err := s.SetReviewState(ctx, state)
	require.NoError(t, err)
	require.Equal(t, progress.Version, replayed.Version)
	require.Equal(t, apipb.ReviewState_REVIEW_STATE_READ, replayed.Items[0].State)
	require.Empty(t, client.events)
	state.Day = "2000-01-01"
	_, err = s.SetReviewState(ctx, state)
	require.Equal(t, codes.FailedPrecondition, status.Code(err))

	_, err = s.UpdateUserSetting(ctx, &apipb.UpdateUserSettingRequest{
		UserSetting: &apipb.UserSetting{Name: "users/review-owner/settings/TAGS", Value: &apipb.UserSetting_TagsSetting_{
			TagsSetting: &apipb.UserSetting_TagsSetting{Tags: map[string]*apipb.UserSetting_TagMetadata{"work": {BlurContent: true}}},
		}},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"tags"}},
	})
	require.NoError(t, err)
	require.Equal(t, reviewChangedSSEFrame, string(mustReceive(t, client.events, time.Second)))
	item, err = s.GetReviewItem(ctx, request)
	require.NoError(t, err)
	require.Nil(t, item.Memo)
	require.Empty(t, item.Review.Items)
	require.Zero(t, item.Review.ProcessedCount)
	require.Greater(t, item.Review.Version, progress.Version)
}
