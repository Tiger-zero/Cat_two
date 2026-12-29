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
	row := tx.QueryRowContext(ctx, "SELECT id FROM memo WHERE "+where+" AND uid=?", append(args, uid)...)
	if err := row.Scan(&source); err != nil {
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
	const roots = `SELECT ?
		UNION SELECT memo_id FROM memo_relation WHERE related_memo_id=? AND type IN ('REFERENCE','ANNOTATION')
		UNION SELECT related_memo_id FROM memo_relation WHERE memo_id=? AND type IN ('REFERENCE','ANNOTATION')`
	memos, err := readableRelated(ctx, tx, owner, settings.Never, roots, source, source, source)
	if err != nil {
		return nil, err
	}
	origin, ok := memos[source]
	if !ok {
		return nil, store.ErrMemoPermissionDenied
	}
	if candidates.LeafTags != nil {
		if err := addSharedLeaves(ctx, tx, owner, settings.Never, memos, candidates.LeafTags(origin.Tags)); err != nil {
			return nil, err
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

func readableRelated(ctx context.Context, tx dbExecutor, owner int32, never []string, roots string, args ...any) (map[int32]store.ReviewMemo, error) {
	memos, err := reviewMemos(ctx, tx, owner, roots, args...)
	if err != nil {
		return nil, err
	}
	eligible, err := reviewEligibility(ctx, tx, owner, memos, time.Time{}, nil, never)
	if err != nil {
		return nil, err
	}
	for id := range memos {
		if !eligible(id) {
			delete(memos, id)
		}
	}
	return memos, nil
}

// Direct connections have higher priority and are already in memos. Stream
// remaining IDs in compareRelated order and stop only after enough readable
// roots pass the full source-chain check in the same transaction.
func addSharedLeaves(ctx context.Context, tx dbExecutor, owner int32, never []string, memos map[int32]store.ReviewMemo, leaves []string) error {
	if len(leaves) == 0 {
		return nil
	}
	paths, err := json.Marshal(leaves)
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT m.id FROM memo m, json_each(m.payload,'$.tags') t
			WHERE m.creator_id=? AND m.deleted_ts IS NULL AND t.value IN (SELECT value FROM json_each(?))
			AND NOT EXISTS (SELECT 1 FROM json_each(m.payload,'$.tags') child WHERE instr(child.value, t.value || '/') = 1)
			GROUP BY m.id ORDER BY count(DISTINCT t.value) DESC,m.created_ts DESC,m.uid`, owner, string(paths))
	if err != nil {
		return err
	}
	var found int
	return visitReadable(ctx, tx, owner, never, rows, memos, func(id int32, m store.ReviewMemo) bool {
		memos[id] = m
		found++
		return found < store.RelatedMemoLimit
	})
}

// visitReadable consumes ordered candidate IDs in batches. Annotation sources
// help authorize each root, but do not become extra results.
func visitReadable(ctx context.Context, tx dbExecutor, owner int32, never []string, rows *sql.Rows, skip map[int32]store.ReviewMemo, visit func(int32, store.ReviewMemo) bool) error {
	defer rows.Close()
	ids := make([]int32, 0, 64)
	for {
		ids = ids[:0]
		for len(ids) < cap(ids) && rows.Next() {
			var id int32
			if err := rows.Scan(&id); err != nil {
				return err
			}
			if _, exists := skip[id]; !exists {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			return rows.Err()
		}
		raw, err := json.Marshal(ids)
		if err != nil {
			return err
		}
		batch, err := readableRelated(ctx, tx, owner, never, "SELECT value FROM json_each(?)", string(raw))
		if err != nil {
			return err
		}
		for _, id := range ids {
			if m, ok := batch[id]; ok && !visit(id, m) {
				return rows.Err()
			}
		}
	}
}
