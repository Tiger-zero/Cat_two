package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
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

	_, err = client.GetReviewRule(ctx, connect.NewRequest(&apipb.GetReviewRuleRequest{}))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	_, err = client.SaveReviewRule(ctx, connect.NewRequest(&apipb.SaveReviewRuleRequest{}))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	_, err = client.CreateReviewAnnotation(ctx, connect.NewRequest(&apipb.CreateReviewAnnotationRequest{}))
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
	require.Equal(t, []string{"work"}, item.Memo.Tags)
	current, err := s.Store.GetMemo(ctx, &store.FindMemo{ID: &memo.ID})
	require.NoError(t, err)
	require.Equal(t, reviewMemoRevision(current), item.Memo.Revision)
	require.NotEqual(t, MemoRevision(current), item.Memo.Revision)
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
	require.Equal(t, reviewProgressSSEFrame, string(mustReceive(t, client.events, time.Second)))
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
	require.Equal(t, "data: {\"type\":\"review.changed\",\"tagsChanged\":true}\n\n", string(mustReceive(t, client.events, time.Second)))
	item, err = s.GetReviewItem(ctx, request)
	require.NoError(t, err)
	require.Nil(t, item.Memo)
	require.Empty(t, item.Review.Items)
	require.Zero(t, item.Review.ProcessedCount)
	require.Greater(t, item.Review.Version, progress.Version)
}

func TestReviewRuleChanges(t *testing.T) {
	s := newIntegrationService(t)
	owner := createSpaceTestUser(t.Context(), t, s, "review-rules", store.RoleUser)
	ctx := auth.ApplyToContext(t.Context(), &auth.AuthResult{Claims: &auth.UserClaims{UserID: owner.ID, SessionID: "browser"}})
	initial, err := s.GetReviewRule(ctx, &apipb.GetReviewRuleRequest{})
	require.NoError(t, err)
	require.EqualValues(t, 8, initial.Current.Count)
	require.Nil(t, initial.Pending)
	save := &apipb.SaveReviewRuleRequest{ExpectedVersion: initial.Version, Rule: &apipb.ReviewRule{Count: 8, Include: []string{"work"}}}
	settings, err := s.SaveReviewRule(ctx, save)
	require.NoError(t, err)
	require.Nil(t, settings.Pending)
	require.Equal(t, save.Rule.Include, settings.Current.Include)
	_, err = s.SaveReviewRule(ctx, save)
	require.Equal(t, codes.Aborted, status.Code(err))
	save.ExpectedVersion = settings.Version
	save.Rule.Untagged = true
	_, err = s.SaveReviewRule(ctx, save)
	require.Equal(t, codes.InvalidArgument, status.Code(err))

	for i := range 9 {
		tag := fmt.Sprintf("work/%d", i)
		if i == 8 {
			tag = "workshop"
		}
		_, err := s.Store.CreateMemo(ctx, &store.Memo{
			UID: fmt.Sprintf("sample-%d", i), CreatorID: owner.ID, Visibility: store.Private, CreatedTs: 1,
			Content: "#" + tag, Payload: &storepb.MemoPayload{Tags: []string{tag}},
		})
		require.NoError(t, err)
	}
	day, err := s.GetOrCreateDailyReview(ctx, &apipb.GetOrCreateDailyReviewRequest{})
	require.NoError(t, err)
	require.Len(t, day.Items, 8)
	for _, item := range day.Items {
		require.NotEqual(t, "memos/sample-8", item.Memo)
	}
	for index, item := range day.Items[:4] {
		state := apipb.ReviewState_REVIEW_STATE_READ
		if index == 3 {
			state = apipb.ReviewState_REVIEW_STATE_SKIPPED
		}
		day, err = s.SetReviewState(ctx, &apipb.SetReviewStateRequest{Day: day.Day, Memo: item.Memo, State: state})
		require.NoError(t, err)
	}
	require.EqualValues(t, 4, day.ProcessedCount)
	request := &apipb.GetReviewItemRequest{Day: day.Day, Memo: day.Items[0].Memo}
	first, err := s.GetReviewItem(ctx, request)
	require.NoError(t, err)
	save.Rule = &apipb.ReviewRule{Count: 4, Months: 3}
	save.Never = first.Memo.Tags
	client := s.SSEHub.Subscribe()
	defer s.SSEHub.Unsubscribe(client)
	settings, err = s.SaveReviewRule(ctx, save)
	require.NoError(t, err)
	require.Equal(t, reviewChangedSSEFrame, string(mustReceive(t, client.events, time.Second)))
	require.EqualValues(t, 8, settings.Current.Count)
	require.EqualValues(t, 4, settings.Pending.Count)
	require.Equal(t, store.ReviewMidnight(time.Now()).AddDate(0, 0, 1).Format(time.DateOnly), settings.PendingDay)
	hidden, err := s.GetReviewItem(ctx, request)
	require.NoError(t, err)
	require.Nil(t, hidden.Memo)
	require.EqualValues(t, 3, hidden.Review.ProcessedCount)
	require.EqualValues(t, 7, hidden.Review.TotalCount)
	settings, err = s.SaveReviewRule(ctx, &apipb.SaveReviewRuleRequest{ExpectedVersion: settings.Version, Rule: settings.Current})
	require.NoError(t, err)
	require.Nil(t, settings.Pending)
	hidden, err = s.GetReviewItem(ctx, request)
	require.NoError(t, err)
	require.Nil(t, hidden.Memo)
}

func TestReviewPrivacyAfterTagRenameAndRestore(t *testing.T) {
	s := newIntegrationService(t)
	owner := createSpaceTestUser(t.Context(), t, s, "review-owner", store.RoleUser)
	ctx := auth.ApplyToContext(t.Context(), &auth.AuthResult{Claims: &auth.UserClaims{UserID: owner.ID, SessionID: "browser"}})
	add := func(id, tag string) *apipb.Memo {
		t.Helper()
		memo, err := s.CreateMemo(ctx, &apipb.CreateMemoRequest{MemoId: id, Memo: &apipb.Memo{
			Content: "#" + tag + " #shared", CreateTime: timestamppb.New(time.Unix(1, 0)),
		}})
		require.NoError(t, err)
		return memo
	}
	add("moved", "private")
	add("archived", "private/a")
	history := add("history", "private/b")
	sibling := add("sibling", "privateExtra")
	_, err := s.SaveReviewRule(ctx, &apipb.SaveReviewRuleRequest{ExpectedVersion: 1, Rule: &apipb.ReviewRule{Count: 8}, Never: []string{"private"}})
	require.NoError(t, err)
	_, err = s.DeleteMemo(ctx, &apipb.DeleteMemoRequest{Name: "memos/archived"})
	require.NoError(t, err)

	w := httptest.NewRecorder()
	s.renameMemoTag(w, httptest.NewRequestWithContext(ctx, http.MethodPost, "/internal/tags/rename", strings.NewReader(`{"oldName":"private","newName":"secret"}`)))
	require.Equal(t, http.StatusOK, w.Code, "%s", w.Body)
	require.Equal(t, http.StatusNoContent, runMemoTrashRequest(t, s, owner, http.MethodPost, "/internal/trash/archived/restore").Code)
	previous, err := s.GetMemoVersion(ctx, &apipb.GetMemoVersionRequest{Parent: history.Name, Revision: 1})
	require.NoError(t, err)
	require.Equal(t, history.Content, previous.Content)
	current, err := s.GetMemo(ctx, &apipb.GetMemoRequest{Name: history.Name})
	require.NoError(t, err)
	_, err = s.UpdateMemo(ctx, &apipb.UpdateMemoRequest{
		ExpectedRevision: current.Revision, Memo: &apipb.Memo{Name: history.Name, Content: previous.Content},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"content"}},
	})
	require.NoError(t, err)

	day, err := s.GetOrCreateDailyReview(ctx, &apipb.GetOrCreateDailyReviewRequest{})
	require.NoError(t, err)
	require.Len(t, day.Items, 1)
	require.Equal(t, sibling.Name, day.Items[0].Memo)
	related, err := s.ListRelatedMemos(ctx, &apipb.ListRelatedMemosRequest{Parent: sibling.Name})
	require.NoError(t, err)
	require.Empty(t, related.Memos)
}

func TestReviewAnnotationSourceAndSelection(t *testing.T) {
	s := newIntegrationService(t)
	owner := createSpaceTestUser(t.Context(), t, s, "reader", store.RoleUser)
	ctx := auth.ApplyToContext(t.Context(), &auth.AuthResult{Claims: &auth.UserClaims{UserID: owner.ID, SessionID: "browser"}})
	add := func(content, source string, refs ...*apipb.MemoRelation) *apipb.Memo {
		t.Helper()
		m, err := s.CreateMemo(ctx, &apipb.CreateMemoRequest{Memo: &apipb.Memo{
			Content: content, AnnotationOf: source, Relations: refs, CreateTime: timestamppb.New(time.Unix(1, 0)),
		}})
		require.NoError(t, err)
		return m
	}
	source := add("original #private", "")
	note := add("my thought", source.Name)
	yesterday := store.ReviewMidnight(time.Now()).AddDate(0, 0, -1)
	_, err := s.Store.ApplyReview(ctx, &store.ReviewMutation{
		UserID: owner.ID, Today: yesterday, NowTs: yesterday.Unix(), RuleVersion: 1, Candidates: []string{strings.TrimPrefix(note.Name, "memos/")},
	})
	require.NoError(t, err)
	for range 6 {
		add("reference", "", &apipb.MemoRelation{Type: apipb.MemoRelation_REFERENCE, RelatedMemo: &apipb.MemoRelation_MemoRef{Name: note.Name}})
	}
	day, err := s.GetOrCreateDailyReview(ctx, &apipb.GetOrCreateDailyReviewRequest{})
	require.NoError(t, err)
	related, err := s.ListRelatedMemos(ctx, &apipb.ListRelatedMemosRequest{Parent: note.Name})
	require.NoError(t, err)
	require.Len(t, related.Memos, 5)
	for _, item := range related.Memos {
		require.NotEqual(t, source.Name, item.Name)
	}

	req := &apipb.GetReviewItemRequest{Day: day.Day, Memo: source.Name}
	fresh, err := s.GetReviewItem(ctx, req)
	require.NoError(t, err)
	require.False(t, fresh.RecentlySelected)
	req.ShowSource = true
	none, err := s.GetReviewItem(ctx, req)
	require.NoError(t, err)
	require.Nil(t, none.Memo)

	req.Memo, req.ShowSource = note.Name, false
	item, err := s.GetReviewItem(ctx, req)
	require.NoError(t, err)
	require.True(t, item.RecentlySelected)
	require.Equal(t, source.Name, item.GetMemo().GetAnnotationOf())
	require.Empty(t, item.Memo.Relations)
	req.ShowSource = true
	original, err := s.GetReviewItem(ctx, req)
	require.NoError(t, err)
	require.Equal(t, source.Content, original.GetMemo().GetContent())
	require.Equal(t, source.Name, original.Memo.Name)
	require.Zero(t, original.Review.ProcessedCount)
	_, err = s.SaveReviewRule(ctx, &apipb.SaveReviewRuleRequest{ExpectedVersion: 1, Rule: &apipb.ReviewRule{Count: 8}, Never: []string{"private"}})
	require.NoError(t, err)
	hidden, err := s.GetReviewItem(ctx, req)
	require.NoError(t, err)
	require.Nil(t, hidden.Memo)
	require.False(t, hidden.RecentlySelected)
}
