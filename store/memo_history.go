package store

import (
	"context"
	"time"
)

// MemoVersionRetention applies to the snapshot time, regardless of a memo's editable timestamps.
const MemoVersionRetention = 30 * 24 * time.Hour

// MemoVersion is the Markdown body immediately before a committed edit.
type MemoVersion struct {
	Revision   int64
	SnapshotTs int64
	Content    string
}

// ListMemoVersions returns metadata newest first, before an exclusive revision cursor (zero starts at the newest).
func (s *Store) ListMemoVersions(ctx context.Context, creatorID, memoID int32, before int64, limit int) ([]*MemoVersion, error) {
	return s.driver.ListMemoVersions(ctx, creatorID, memoID, before, limit)
}

// GetMemoVersion returns nil if the version is missing, expired or no longer readable.
func (s *Store) GetMemoVersion(ctx context.Context, creatorID, memoID int32, revision int64) (*MemoVersion, error) {
	return s.driver.GetMemoVersion(ctx, creatorID, memoID, revision)
}

// PruneMemoVersions deletes expired snapshots during scheduled storage maintenance.
func (s *Store) PruneMemoVersions(ctx context.Context, now time.Time) error {
	return s.driver.PruneMemoVersions(ctx, now.Add(-MemoVersionRetention).Unix())
}
