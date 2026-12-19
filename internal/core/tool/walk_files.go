package tool

import "context"

// WalkFiles visits the files under root with the same ignore and hidden-folder
// rules as the search tools. Every entry the walk reaches, file or folder,
// counts against budget; the walk ends once the budget is spent (budget <= 0
// means unlimited). fn receives the slash-separated path relative to root and
// returns true to stop. WalkFiles reports whether the budget ended the walk.
func WalkFiles(ctx context.Context, root string, budget int, fn func(rel string) bool) (exhausted bool, err error) {
	seen := 0
	err = walkTree(ctx, root, walkOptions{Dirs: true}, func(e walkEntry) bool {
		seen++
		if !e.IsDir && fn(e.Rel) {
			return true
		}
		if budget > 0 && seen >= budget {
			exhausted = true
			return true
		}
		return false
	})
	return exhausted, err
}
