package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/pkg/errors"

	"github.com/usememos/memos/store"
)

// RelatedMemoPreviews never opens a Markdown file. A read transaction keeps
// the previews consistent with the metadata, source chain and privacy settings.
func (d *DB) RelatedMemoPreviews(ctx context.Context, owner int32, uid string, candidates store.RelatedSelection) ([]*store.Memo, error) {
	tx, err := d.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	where, args := activeTopLevelMemos(owner)
	var source int32
	var raw []byte
	row := tx.QueryRowContext(ctx, "SELECT id, payload -> '$.tags' FROM memo WHERE "+where+" AND uid=?", append(args, uid)...)
	if err := row.Scan(&source, &raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, store.ErrMemoPermissionDenied
		}
		return nil, err
	}
	settings, err := readReviewSettings(ctx, tx, owner, store.ReviewMidnight(time.Now()).Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	if settings.NeedsReview {
		return nil, store.ErrReviewPrivacy
	}
	tags, err := store.DecodeMemoTags(raw)
	if err != nil {
		return nil, err
	}
	var leaves []string
	if candidates.LeafTags != nil {
		leaves = candidates.LeafTags(tags)
	}
	memos, err := relatedCandidates(ctx, tx, owner, source, leaves)
	if err != nil {
		return nil, err
	}
	eligible, err := reviewEligibility(ctx, tx, owner, memos, time.Time{}, nil, settings.Never)
	if err != nil {
		return nil, err
	}
	if !eligible(source) {
		return nil, store.ErrMemoPermissionDenied
	}
	for id := range memos {
		if !eligible(id) {
			delete(memos, id)
		}
	}
	references, err := listMemoRelations(ctx, tx, &store.FindMemoRelation{
		MemoIDList: []int32{source}, Type: new(store.MemoRelationReference),
	})
	if err != nil {
		return nil, err
	}
	uids := candidates.Pick(source, memos, references)
	if len(uids) == 0 {
		return nil, nil
	}
	return listMemos(ctx, tx, &store.FindMemo{
		UIDList: uids, Access: &store.MemoAccessScope{UserID: &owner},
		ExcludeComments: true, ExcludeContent: true, IncludeContentPreview: true,
	})
}

// Restrict the recursive source check to the candidate IDs. Keep only
// exact leaves in the tag branch so a common ancestor cannot pull in every child.
func relatedCandidates(ctx context.Context, tx dbExecutor, owner, source int32, leaves []string) (map[int32]store.ReviewMemo, error) {
	roots := `SELECT ?
		UNION SELECT memo_id FROM memo_relation WHERE related_memo_id=? AND type IN ('REFERENCE','ANNOTATION')
		UNION SELECT related_memo_id FROM memo_relation WHERE memo_id=? AND type IN ('REFERENCE','ANNOTATION')`
	args := []any{source, source, source}
	if len(leaves) != 0 {
		paths, err := json.Marshal(leaves)
		if err != nil {
			return nil, err
		}
		roots += ` UNION SELECT m.id FROM memo m, json_each(m.payload,'$.tags') t
			WHERE m.creator_id=? AND m.deleted_ts IS NULL AND t.value IN (SELECT value FROM json_each(?))
			AND NOT EXISTS (SELECT 1 FROM json_each(m.payload,'$.tags') child WHERE instr(child.value, t.value || '/') = 1)`
		args = append(args, owner, string(paths))
	}
	return reviewMemos(ctx, tx, owner, roots, args...)
}
