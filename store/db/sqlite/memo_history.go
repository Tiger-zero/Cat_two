package sqlite

import (
	"context"
	"database/sql"
	"time"

	"github.com/pkg/errors"

	"github.com/usememos/memos/store"
)

// Recheck ownership, trash and expiry in the same statement that reads the snapshot.
func memoVersionScope(creatorID, memoID int32) (string, []any) {
	args := []any{memoID, time.Now().Add(-store.MemoVersionRetention).Unix()}
	access := sqliteMemoAccessPredicate(&store.MemoAccessScope{UserID: &creatorID}, "m", &args)
	return ` FROM memo_version v JOIN memo m ON m.id=v.memo_id AND m.creator_id=v.creator_id
		WHERE v.memo_id=? AND v.snapshot_ts>? AND ` + access, args
}

func (d *DB) ListMemoVersions(ctx context.Context, creatorID, memoID int32, before int64, limit int) ([]*store.MemoVersion, error) {
	scope, args := memoVersionScope(creatorID, memoID)
	if before != 0 {
		scope += " AND v.revision < ?"
		args = append(args, before)
	}
	rows, err := d.db.QueryContext(ctx, "SELECT v.revision, v.snapshot_ts"+scope+" ORDER BY v.revision DESC LIMIT ?", append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var versions []*store.MemoVersion
	for rows.Next() {
		v := &store.MemoVersion{}
		if err := rows.Scan(&v.Revision, &v.SnapshotTs); err != nil {
			return nil, err
		}
		versions = append(versions, v)
	}
	return versions, rows.Err()
}

func (d *DB) GetMemoVersion(ctx context.Context, creatorID, memoID int32, revision int64) (*store.MemoVersion, error) {
	scope, args := memoVersionScope(creatorID, memoID)
	v := &store.MemoVersion{Revision: revision}
	err := d.db.QueryRowContext(ctx, "SELECT v.snapshot_ts, v.content"+scope+" AND v.revision=?", append(args, revision)...).Scan(&v.SnapshotTs, &v.Content)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return v, nil
}

func (d *DB) PruneMemoVersions(ctx context.Context, cutoff int64) error {
	_, err := d.db.ExecContext(ctx, "DELETE FROM memo_version WHERE snapshot_ts <= ?", cutoff)
	return err
}
