package sqlite

import (
	"context"

	"github.com/usememos/memos/store"
)

func (d *DB) GetMemoBodyNamespace(ctx context.Context) (string, error) {
	var namespace string
	err := d.db.QueryRowContext(ctx, `SELECT namespace FROM memo_body_namespace WHERE id = 1`).Scan(&namespace)
	return namespace, err
}

func (d *DB) ListMemoBodyDigests(ctx context.Context) ([]string, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT DISTINCT body_digest FROM memo WHERE body_digest != ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var digests []string
	for rows.Next() {
		var digest string
		if err := rows.Scan(&digest); err != nil {
			return nil, err
		}
		digests = append(digests, digest)
	}
	return digests, rows.Err()
}

func (d *DB) ListMemoBodyReferences(ctx context.Context, afterID int32, limit int) ([]store.MemoBodyReference, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT id, body_digest FROM memo WHERE id > ? AND body_digest != '' ORDER BY id LIMIT ?`, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var bodies []store.MemoBodyReference
	for rows.Next() {
		var body store.MemoBodyReference
		if err := rows.Scan(&body.ID, &body.Digest); err != nil {
			return nil, err
		}
		bodies = append(bodies, body)
	}
	return bodies, rows.Err()
}

func (d *DB) GetMemoBodyProjection(ctx context.Context, id int32, digest string) (string, error) {
	var content string
	err := d.db.QueryRowContext(ctx, `SELECT content FROM memo WHERE id = ? AND body_digest = ?`, id, digest).Scan(&content)
	return content, err
}

// PendingMemoBodies returns retired digests together with their current references.
// The store excludes concurrent body publication and deletion while draining this page.
func (d *DB) PendingMemoBodies(ctx context.Context, after string) ([]store.MemoBodyCleanup, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT digest, EXISTS (
        SELECT 1 FROM memo WHERE body_digest != '' AND body_digest = digest)
        FROM memo_body_cleanup WHERE digest > ? ORDER BY digest LIMIT 128`, after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []store.MemoBodyCleanup
	for rows.Next() {
		var job store.MemoBodyCleanup
		if err := rows.Scan(&job.Digest, &job.Referenced); err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

func (d *DB) QueueMemoBody(ctx context.Context, digest string) error {
	_, err := d.db.ExecContext(ctx, "INSERT OR IGNORE INTO memo_body_cleanup (digest) VALUES (?)", digest)
	return err
}

func (d *DB) CompleteMemoBody(ctx context.Context, digest string) error {
	_, err := d.db.ExecContext(ctx, "DELETE FROM memo_body_cleanup WHERE digest = ?", digest)
	return err
}
