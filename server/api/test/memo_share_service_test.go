package test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/store"
	teststore "github.com/usememos/memos/store/test"
)

func TestDeleteMemoShare_VerifiesShareBelongsToMemo(t *testing.T) {
	ctx := context.Background()

	ts := NewTestService(t)
	defer ts.Cleanup()

	userOne, err := ts.CreateRegularUser(ctx, "share-owner-one")
	require.NoError(t, err)
	userTwo, err := ts.CreateRegularUser(ctx, "share-owner-two")
	require.NoError(t, err)

	userOneCtx := ts.CreateUserContext(ctx, userOne.ID)
	userTwoCtx := ts.CreateUserContext(ctx, userTwo.ID)

	memoOne, err := ts.Service.CreateMemo(userOneCtx, &apipb.CreateMemoRequest{
		Memo: &apipb.Memo{
			Content:    "memo one",
			Visibility: apipb.Visibility_PRIVATE,
		},
	})
	require.NoError(t, err)

	memoTwo, err := ts.Service.CreateMemo(userTwoCtx, &apipb.CreateMemoRequest{
		Memo: &apipb.Memo{
			Content:    "memo two",
			Visibility: apipb.Visibility_PRIVATE,
		},
	})
	require.NoError(t, err)

	const shareToken = "legacy-share-two"
	seedLegacyMemoShare(ctx, t, ts, memoTwo.Name, userTwo.ID, shareToken, nil)
	forgedName := memoOne.Name + "/shares/" + shareToken

	_, err = ts.Service.DeleteMemoShare(userOneCtx, &apipb.DeleteMemoShareRequest{
		Name: forgedName,
	})
	require.Error(t, err)
	require.Equal(t, codes.NotFound, status.Code(err))

	requireSharePresent(ctx, t, ts, shareToken)
}

func TestDeleteMemoShare_OwnerCanRevokeShare(t *testing.T) {
	ctx := t.Context()
	ts := NewTestService(t)
	defer ts.Cleanup()

	owner, err := ts.CreateHostUser(ctx, "share-owner")
	require.NoError(t, err)
	ownerCtx := ts.CreateUserContext(ctx, owner.ID)
	memo, err := ts.Service.CreateMemo(ownerCtx, &apipb.CreateMemoRequest{
		Memo: &apipb.Memo{Content: "Private memo", Visibility: apipb.Visibility_PRIVATE},
	})
	require.NoError(t, err)
	const shareToken = "retired-share"
	shareName := seedLegacyMemoShare(ctx, t, ts, memo.Name, owner.ID, shareToken, nil)

	_, err = ts.Service.DeleteMemoShare(ownerCtx, &apipb.DeleteMemoShareRequest{Name: shareName})
	require.NoError(t, err)
	storedShare, err := ts.Store.GetMemoShare(ctx, &store.FindMemoShare{UID: new(shareToken)})
	require.NoError(t, err)
	require.Nil(t, storedShare)
}

func TestDeleteMemoShare_OwnerCanRevokeLegacyAdminShare(t *testing.T) {
	ctx := context.Background()
	ts := NewTestService(t)
	defer ts.Cleanup()

	owner, err := ts.CreateRegularUser(ctx, "legacy-share-owner")
	require.NoError(t, err)
	legacyAdmin, err := ts.CreateHostUser(ctx, "legacy-share-admin")
	require.NoError(t, err)
	ownerCtx := ts.CreateUserContext(ctx, owner.ID)

	memo, err := ts.Service.CreateMemo(ownerCtx, &apipb.CreateMemoRequest{Memo: &apipb.Memo{
		Content:    "memo with a legacy admin share",
		Visibility: apipb.Visibility_PRIVATE,
	}})
	require.NoError(t, err)
	const shareToken = "legacy-admin-created-share"
	shareName := seedLegacyMemoShare(ctx, t, ts, memo.Name, legacyAdmin.ID, shareToken, nil)
	adminCtx := ts.CreateUserContext(ctx, legacyAdmin.ID)
	_, err = ts.Service.ListMemoShares(adminCtx, &apipb.ListMemoSharesRequest{Parent: memo.Name})
	require.Equal(t, codes.PermissionDenied, status.Code(err))
	_, err = ts.Service.DeleteMemoShare(adminCtx, &apipb.DeleteMemoShareRequest{Name: shareName})
	require.Equal(t, codes.PermissionDenied, status.Code(err))

	shares, err := ts.Service.ListMemoShares(ownerCtx, &apipb.ListMemoSharesRequest{Parent: memo.Name})
	require.NoError(t, err)
	require.Len(t, shares.MemoShares, 1)
	require.Equal(t, shareName, shares.MemoShares[0].Name)
	_, err = ts.Service.DeleteMemoShare(ownerCtx, &apipb.DeleteMemoShareRequest{Name: shareName})
	require.NoError(t, err)

	share, err := ts.Store.GetMemoShare(ctx, &store.FindMemoShare{UID: new(shareToken)})
	require.NoError(t, err)
	require.Nil(t, share)
}

func seedLegacyMemoShare(ctx context.Context, t *testing.T, ts *TestService, memoName string, creatorID int32, token string, expiresTs *int64) string {
	t.Helper()
	_, err := teststore.SeedLegacyMemoShare(ctx, ts.Store, &store.MemoShare{
		UID: token, MemoID: parseMemoIDFromNameForTest(t, ts, memoName), CreatorID: creatorID, ExpiresTs: expiresTs,
	})
	require.NoError(t, err)
	return memoName + "/shares/" + token
}

func parseMemoIDFromNameForTest(t *testing.T, ts *TestService, memoName string) int32 {
	t.Helper()

	memoUID, ok := strings.CutPrefix(memoName, "memos/")
	require.True(t, ok, "memo name must start with memos/: %s", memoName)

	memo, err := ts.Store.GetMemo(context.Background(), &store.FindMemo{UID: &memoUID})
	require.NoError(t, err)
	require.NotNil(t, memo)

	return memo.ID
}

func requireSharePresent(ctx context.Context, t *testing.T, ts *TestService, token string) {
	t.Helper()
	share, err := ts.Store.GetMemoShare(ctx, &store.FindMemoShare{UID: &token})
	require.NoError(t, err)
	require.NotNil(t, share)
}
