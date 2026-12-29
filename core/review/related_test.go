package review

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/usememos/memos/core/memopayload"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

type failedPreviewReader struct{}

func (failedPreviewReader) RelatedMemoPreviews(_ context.Context, _ int32, _ string, selection store.RelatedSelection) ([]*store.Memo, error) {
	selection.Pick(1, map[int32]store.ReviewMemo{
		1: {UID: "anchor", Tags: []string{"shared"}},
		2: {UID: "other", Tags: []string{"shared"}},
	}, nil)
	return nil, ErrUnavailable
}

func TestRelatedDiscardsRankingOnPreviewFailure(t *testing.T) {
	got, err := Related(t.Context(), failedPreviewReader{}, 1, "anchor", false)
	require.ErrorIs(t, err, ErrUnavailable)
	require.Nil(t, got)
}

func TestRelatedRanking(t *testing.T) {
	db, owner, _ := dailyFixture(t)
	ctx := t.Context()
	add := func(uid string, created int64, source *int32, tags ...string) int32 {
		t.Helper()
		m := &store.Memo{UID: uid, CreatorID: owner, CreatedTs: created, Visibility: store.Private,
			Content: strings.Repeat(uid, 2000), Payload: &storepb.MemoPayload{Tags: tags}}
		require.NoError(t, db.ApplyMemoMutation(ctx, &store.MemoMutation{MemoCreate: m, AnnotationTargetID: source}))
		return m.ID
	}

	parent := add("parent", 1, nil)
	origin := add("anchor", 2, &parent, "项目", "项目/计划", "项目/签约", "周五")
	in := add("in", 3, &origin, "项目/计划")
	out := add("out", 4, nil)
	add("child", 5, &origin)
	add("exact", 6, nil, "周五", "项目/签约")
	add("similar", 7, nil, "项目", "项目/计划/预算")
	add("a", 8, nil, "周五")
	add("b", 8, nil, "周五", "周五")
	for _, pair := range [][2]int32{{origin, out}, {in, origin}, {origin, in}} {
		_, err := db.UpsertMemoRelation(ctx, &store.MemoRelation{MemoID: pair[0], RelatedMemoID: pair[1], Type: store.MemoRelationReference})
		require.NoError(t, err)
	}
	got, err := Related(ctx, db, owner, "anchor", false)
	require.NoError(t, err)
	require.Len(t, got, 5)
	for i, uid := range []string{"in", "out", "child", "parent", "exact"} {
		require.Equal(t, uid, got[i].UID)
		require.Equal(t, []RelatedReason{Reference, Reference, Annotation, Annotation, SharedTag}[i], got[i].Reason)
		require.Equal(t, strings.Repeat(uid, 2000)[:1024], got[i].ContentPreview)
	}
	require.ElementsMatch(t, []string{"项目/签约", "周五"}, got[4].SharedTags)
	require.Equal(t, int64(6), got[4].CreatedTs)

	hidden, err := Related(ctx, db, owner, "anchor", true)
	require.NoError(t, err)
	require.Equal(t, got[1:4], hidden)
	a, err := Related(ctx, db, owner, "exact", false)
	require.NoError(t, err)
	require.Len(t, a, 3)
	require.Equal(t, "anchor", a[0].UID)
	require.Equal(t, "a", a[1].UID)
	require.Equal(t, "b", a[2].UID)
	none, err := Related(ctx, db, owner, "similar", false)
	require.NoError(t, err)
	require.Empty(t, none)

	var count int
	for _, table := range []string{"review_day", "review_item"} {
		require.NoError(t, db.GetDriver().GetDB().QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&count))
		require.Zero(t, count)
	}
	require.NoError(t, db.GetDriver().GetDB().QueryRowContext(ctx, "SELECT COUNT(*) FROM memo_relation").Scan(&count))
	require.Equal(t, 6, count)
}

func TestRelatedPrivacy(t *testing.T) {
	db, owner, _ := dailyFixture(t)
	ctx := t.Context()
	parent, err := db.CreateMemo(ctx, &store.Memo{UID: "source", CreatorID: owner, Visibility: store.Private, Payload: &storepb.MemoPayload{Tags: []string{"private/one"}}})
	require.NoError(t, err)
	source := parent
	for _, uid := range []string{"child", "grandchild"} {
		m := &store.Memo{UID: uid, CreatorID: owner, Visibility: store.Private, Payload: &storepb.MemoPayload{Tags: []string{"common"}}}
		require.NoError(t, db.ApplyMemoMutation(ctx, &store.MemoMutation{MemoCreate: m, AnnotationTargetID: &source.ID}))
		source = m
	}
	anchor, err := db.CreateMemo(ctx, &store.Memo{UID: "anchor", CreatorID: owner, Visibility: store.Private, Payload: &storepb.MemoPayload{Tags: []string{"common"}}})
	require.NoError(t, err)
	_, err = db.UpsertMemoRelation(ctx, &store.MemoRelation{MemoID: anchor.ID, RelatedMemoID: source.ID, Type: store.MemoRelationReference})
	require.NoError(t, err)
	assertHidden := func() {
		t.Helper()
		got, err := Related(ctx, db, owner, "anchor", false)
		require.NoError(t, err)
		require.Empty(t, got)
		_, err = Related(ctx, db, owner, "grandchild", false)
		require.ErrorIs(t, err, ErrUnavailable)
	}
	setBlur := func(key string) {
		t.Helper()
		tags := &storepb.TagsUserSetting{Tags: map[string]*storepb.UserTagMetadata{
			"private/one": {}, key: {BlurContent: true},
		}}
		_, err := db.UpsertUserSetting(ctx, &storepb.UserSetting{
			UserId: owner, Key: storepb.UserSetting_TAGS, Value: &storepb.UserSetting_Tags{Tags: tags},
		})
		require.NoError(t, err)
	}
	got, err := Related(ctx, db, owner, "anchor", false)
	require.NoError(t, err)
	require.Len(t, got, 2)
	_, err = Related(ctx, db, owner+1, "anchor", false)
	require.ErrorIs(t, err, ErrUnavailable)
	setBlur("private/.*")
	assertHidden()
	setBlur("(")
	_, err = Related(ctx, db, owner, "anchor", false)
	require.ErrorIs(t, err, ErrPrivacy)
	setBlur("unrelated")
	now := time.Now()
	settings, err := db.SaveReviewSettings(ctx, owner, now, 1, store.ReviewRule{Count: 4}, []string{"private"})
	require.NoError(t, err)
	assertHidden()
	_, err = db.SaveReviewSettings(ctx, owner, now, settings.Version, store.ReviewRule{Count: 4}, nil)
	require.NoError(t, err)
	pool := db.GetDriver().GetDB()
	_, err = pool.ExecContext(ctx, "UPDATE memo SET deleted_ts=? WHERE id=?", now.Unix(), parent.ID)
	require.NoError(t, err)
	assertHidden()
	_, err = pool.ExecContext(ctx, "UPDATE memo SET deleted_ts=NULL,creator_id=? WHERE id=?", owner+1, parent.ID)
	require.NoError(t, err)
	assertHidden()
	_, err = pool.ExecContext(ctx, "UPDATE user SET row_status='ARCHIVED' WHERE id=?", owner)
	require.NoError(t, err)
	_, err = Related(ctx, db, owner, "anchor", false)
	require.ErrorIs(t, err, ErrUnavailable)
}

func TestRelatedPreviewUsesSameSnapshot(t *testing.T) {
	db, owner, _ := dailyFixture(t)
	ctx := t.Context()
	for _, uid := range []string{"anchor", "other"} {
		_, err := db.CreateMemo(ctx, &store.Memo{
			UID: uid, CreatorID: owner, Visibility: store.Private, Content: "safe",
			Payload: &storepb.MemoPayload{Tags: []string{"shared"}},
		})
		require.NoError(t, err)
	}

	_, err := db.SaveReviewSettings(ctx, owner, time.Now(), 1, store.ReviewRule{Count: 4}, []string{"private"})
	require.NoError(t, err)

	// A second connection changes the memo after ranking but before reading
	// its preview. Never join old permissions to the newly private content.
	got, err := db.RelatedMemoPreviews(ctx, owner, "anchor", store.RelatedSelection{
		LeafTags: func(tags []string) []string { return tags },
		Pick: func(_ int32, memos map[int32]store.ReviewMemo, _ []*store.MemoRelation) []string {
			require.Len(t, memos, 2)
			_, err := db.GetDriver().GetDB().ExecContext(ctx, `UPDATE memo SET content='secret',
				revision=revision+1, payload='{"tags":["shared","private"]}' WHERE uid='other'`)
			require.NoError(t, err)
			return []string{"other"}
		},
	})
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Empty(t, got[0].Content)
	require.Equal(t, "safe", got[0].ContentPreview)
	again, err := Related(ctx, db, owner, "anchor", false)
	require.NoError(t, err)
	require.Empty(t, again)
}

func TestRelatedLeafPrefilter(t *testing.T) {
	db, owner, _ := dailyFixture(t)
	ctx := t.Context()
	for uid, tags := range map[string][]string{
		"anchor":      {"规划", "a%_", "x"},
		"exact":       {"规划", "规划中/五月", "x/日期"},
		"literal":     {"a%_", "a12/下周"},
		"case":        {"x", "X/Case"},
		"descendants": {"规划", "规划/明年", "x", "x/日期", "a%_", "a%_/下周"},
	} {
		_, err := db.CreateMemo(ctx, &store.Memo{
			UID: uid, CreatorID: owner, Visibility: store.Private, Content: "safe",
			Payload: &storepb.MemoPayload{Tags: tags},
		})
		require.NoError(t, err)
	}
	var candidates []string
	_, err := db.RelatedMemoPreviews(ctx, owner, "anchor", store.RelatedSelection{
		LeafTags: memopayload.LeafTagPaths,
		Pick: func(_ int32, memos map[int32]store.ReviewMemo, _ []*store.MemoRelation) []string {
			for _, m := range memos {
				candidates = append(candidates, m.UID)
			}
			return nil
		},
	})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"anchor", "exact", "literal", "case"}, candidates)
}

// Several pages of higher-ranked hits may be hidden. Only authorized roots
// can occupy the shortlist, and repeated tags must not break ties.
func TestRelatedHotLeaf(t *testing.T) {
	db, owner, _ := dailyFixture(t)
	ctx := t.Context()
	_, err := db.GetDriver().GetDB().ExecContext(ctx, `
		WITH RECURSIVE series(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM series WHERE i<200)
		INSERT INTO memo(uid,creator_id,created_ts,payload)
		SELECT 'memo-'||i,?,i,json_object('tags',json_array('hot','shared','hidden')) FROM series`, owner)
	require.NoError(t, err)
	_, err = db.SaveReviewSettings(ctx, owner, time.Now(), 1, store.ReviewRule{Count: 4}, []string{"hidden"})
	require.NoError(t, err)
	for _, uid := range []string{"anchor", "best", "f", "e", "d", "c", "b", "a"} {
		tags := []string{"hot", "hot"}
		if uid == "anchor" || uid == "best" {
			tags = []string{"hot", "shared"}
		}
		_, err = db.CreateMemo(ctx, &store.Memo{UID: uid, CreatorID: owner, Visibility: store.Private, CreatedTs: 1, Payload: &storepb.MemoPayload{Tags: tags}})
		require.NoError(t, err)
	}
	got, err := Related(ctx, db, owner, "anchor", false)
	require.NoError(t, err)
	require.Len(t, got, 5)
	for i, uid := range []string{"best", "a", "b", "c", "d"} {
		require.Equal(t, uid, got[i].UID)
	}
	_, err = db.RelatedMemoPreviews(ctx, owner, "anchor", store.RelatedSelection{
		LeafTags: memopayload.LeafTagPaths,
		Pick: func(_ int32, memos map[int32]store.ReviewMemo, _ []*store.MemoRelation) []string {
			require.Len(t, memos, 6) // Origin and five readable tag matches.
			return nil
		},
	})
	require.NoError(t, err)
}
