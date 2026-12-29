package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/usememos/memos/store"
)

// ListMemoSummaries paginates after privacy checks. Only the requested page
// needs previews, read under the same snapshot as the tags and source chains.
func (d *DB) ListMemoSummaries(ctx context.Context, find *store.FindMemo) ([]*store.Memo, error) {
	if find.Access == nil || find.Access.UserID == nil || find.Limit == nil || *find.Limit <= 0 {
		return nil, store.ErrMemoPermissionDenied
	}
	clause, args, err := memoListClause(ctx, find)
	if err != nil {
		return nil, err
	}
	tx, err := d.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, "SELECT memo.id"+clause, args...)
	if err != nil {
		return nil, err
	}
	offset := 0
	if find.Offset != nil {
		offset = *find.Offset
	}
	var ids []int32
	// Explicit reference searches respect blur rules, independently of
	// preferences for automatic recommendations and daily review.
	err = visitReadable(ctx, tx, *find.Access.UserID, nil, rows, nil, func(id int32, _ store.ReviewMemo) bool {
		if offset > 0 {
			offset--
			return true
		}
		ids = append(ids, id)
		return len(ids) < *find.Limit
	})
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	previews, err := tx.QueryContext(ctx, `SELECT memo.uid, memo.created_ts, `+memoPreviewSQL+`
		FROM json_each(?) AS page JOIN memo ON memo.id=page.value ORDER BY page.key`, string(raw))
	if err != nil {
		return nil, err
	}
	defer previews.Close()
	result := make([]*store.Memo, 0, len(ids))
	for previews.Next() {
		var m store.Memo
		if err := previews.Scan(&m.UID, &m.CreatedTs, &m.ContentPreview); err != nil {
			return nil, err
		}
		result = append(result, &m)
	}
	return result, previews.Err()
}
