package review

import (
	"cmp"
	"context"
	"slices"

	"github.com/usememos/memos/core/memopayload"
	"github.com/usememos/memos/store"
)

// ErrUnavailable hides the difference between an absent and a private starting memo.
var ErrUnavailable = store.ErrMemoPermissionDenied

// RelatedReason is the strongest connection, in descending priority.
type RelatedReason int

const (
	// Reference includes both incoming and outgoing links.
	Reference RelatedReason = iota + 1
	// Annotation includes the source and its direct annotations.
	Annotation
	// SharedTag requires at least one common full leaf path.
	SharedTag
)

// RelatedMemo carries a bounded Markdown prefix for the normal snippet renderer.
type RelatedMemo struct {
	UID            string
	CreatedTs      int64
	Reason         RelatedReason
	SharedTags     []string
	ContentPreview string
}

// Related selects up to five readable notes without modifying relations or daily progress.
func Related(ctx context.Context, db store.RelatedMemoReader, owner int32, sourceUID string, hideShared bool) ([]RelatedMemo, error) {
	var result []RelatedMemo
	query := store.RelatedSelection{}
	if !hideShared {
		query.LeafTags = memopayload.LeafTagPaths
	}
	query.Pick = func(source int32, memos map[int32]store.ReviewMemo, references []*store.MemoRelation) []string {
		result = rankRelated(source, memos, references, hideShared)
		uids := make([]string, len(result))
		for i, item := range result {
			uids[i] = item.UID
		}
		return uids
	}
	previews, err := db.RelatedMemoPreviews(ctx, owner, sourceUID, query)
	if err != nil {
		return nil, err
	}
	for i, item := range result {
		for _, m := range previews {
			if item.UID == m.UID {
				result[i].ContentPreview = m.ContentPreview
			}
		}
	}
	return result, nil
}

func rankRelated(source int32, memos map[int32]store.ReviewMemo, references []*store.MemoRelation, hideShared bool) []RelatedMemo {
	ref := make(map[int32]bool, len(references))
	for _, edge := range references {
		ref[edge.MemoID] = true
		ref[edge.RelatedMemoID] = true
	}
	origin := memos[source]
	leaves := make(map[string]bool, len(origin.Tags))
	for _, tag := range memopayload.LeafTagPaths(origin.Tags) {
		leaves[tag] = true
	}
	const limit = store.RelatedMemoLimit
	best := make([]RelatedMemo, 0, limit+1)
	// Each UID occurs once in the owner's metadata, even across bidirectional links.
	for id, m := range memos {
		if id == source {
			continue
		}
		var shared []string
		for _, tag := range memopayload.LeafTagPaths(m.Tags) {
			if leaves[tag] {
				shared = append(shared, tag)
			}
		}
		if hideShared && len(shared) != 0 {
			continue
		}
		slices.Sort(shared)
		item := RelatedMemo{UID: m.UID, CreatedTs: m.CreatedTs, SharedTags: slices.Compact(shared)}
		switch {
		case ref[id]:
			item.Reason = Reference
		case m.SourceID != nil && *m.SourceID == source || origin.SourceID != nil && *origin.SourceID == id:
			item.Reason = Annotation
		case len(shared) != 0:
			item.Reason = SharedTag
		default:
			continue
		}
		pos, _ := slices.BinarySearchFunc(best, item, compareRelated)
		if pos < limit {
			best = slices.Insert(best, pos, item)
			best = best[:min(len(best), limit)]
		}
	}
	return best
}

func compareRelated(a, b RelatedMemo) int {
	return cmp.Or(cmp.Compare(a.Reason, b.Reason), cmp.Compare(len(b.SharedTags), len(a.SharedTags)),
		cmp.Compare(b.CreatedTs, a.CreatedTs), cmp.Compare(a.UID, b.UID))
}
