package memopayload

import "strings"

// LeafTagPaths returns the paths that reproduce a memo's tag membership
// without writing its implied ancestors as extra hashtags.
func LeafTagPaths(tags []string) []string {
	ancestors := make(map[string]bool)
	for _, path := range tags {
		for i := strings.LastIndexByte(path, '/'); i >= 0; i = strings.LastIndexByte(path, '/') {
			path = path[:i]
			if ancestors[path] {
				break
			}
			ancestors[path] = true
		}
	}
	var paths []string
	for _, path := range tags {
		if !ancestors[path] {
			paths = append(paths, path)
		}
	}
	return paths
}

// CountTagBranches counts one memo once per tag path and ancestor. Expanding
// the paths also handles older payloads that contain only the literal tags.
func CountTagBranches(counts map[string]int32, tags []string) {
	VisitTagBranches(tags, func(path string) { counts[path]++ })
}

// VisitTagBranches visits each tag and its ancestors once per memo.
func VisitTagBranches(tags []string, visit func(string)) {
	seen := make(map[string]struct{}, len(tags))
	for _, path := range tags {
		for path != "" {
			if _, exists := seen[path]; exists {
				break
			}
			seen[path] = struct{}{}
			visit(path)
			separator := strings.LastIndexByte(path, '/')
			if separator < 0 {
				break
			}
			path = path[:separator]
		}
	}
}
