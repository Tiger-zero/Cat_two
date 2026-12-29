package store

import "context"

// RelatedMemoLimit bounds the final result and each lower-priority shortlist.
const RelatedMemoLimit = 5

// RelatedSelection identifies candidate leaf paths and ranks a privacy-filtered metadata snapshot.
type RelatedSelection struct {
	// A nil LeafTags avoids scanning payloads for tag-only matches.
	LeafTags func([]string) []string
	Pick     func(source int32, memos map[int32]ReviewMemo, references []*MemoRelation) []string
}

// RelatedMemoReader ranks and loads readable memo previews in one snapshot.
type RelatedMemoReader interface {
	RelatedMemoPreviews(ctx context.Context, owner int32, uid string, candidates RelatedSelection) ([]*Memo, error)
}

// RelatedMemoPreviews reads the selected previews under the same snapshot as the tags and access rules.
func (s *Store) RelatedMemoPreviews(ctx context.Context, owner int32, uid string, candidates RelatedSelection) ([]*Memo, error) {
	return s.driver.RelatedMemoPreviews(ctx, owner, uid, candidates)
}
