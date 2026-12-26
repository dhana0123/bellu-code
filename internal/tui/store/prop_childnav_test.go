package store_test

import (
	"fmt"
	"sort"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// cnOrder is an independent oracle: the root first, then each child subtree in
// creation order.
func cnOrder(nodes []store.SessionNode, root string) []string {
	out := []string{root}
	var kids []store.SessionNode
	for _, n := range nodes {
		if n.ParentID == root {
			kids = append(kids, n)
		}
	}
	sort.Slice(kids, func(i, j int) bool { return kids[i].TimeCreated < kids[j].TimeCreated })
	for _, k := range kids {
		out = append(out, cnOrder(nodes, k.ID)...)
	}
	return out
}

// Feature: bellu-code-tui, Property 31: Child-session navigation follows the session tree
// **Validates: Requirements 9.20**
func TestPropChildNav(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(1, 15).Draw(rt, "n")
		times := rapid.Permutation(func() []int64 {
			s := make([]int64, n)
			for i := range s {
				s[i] = int64(i + 1)
			}
			return s
		}()).Draw(rt, "times")
		nodes := make([]store.SessionNode, n)
		for i := range nodes {
			parent := ""
			if i > 0 && rapid.Bool().Draw(rt, fmt.Sprintf("hasParent%d", i)) {
				parent = fmt.Sprintf("s%d", rapid.IntRange(0, i-1).Draw(rt, fmt.Sprintf("parent%d", i)))
			}
			nodes[i] = store.SessionNode{ID: fmt.Sprintf("s%d", i), ParentID: parent, TimeCreated: times[i]}
		}
		// Present the list in a random order.
		perm := rapid.Permutation(nodes).Draw(rt, "listOrder")

		root := nodes[rapid.IntRange(0, n-1).Draw(rt, "pick")]
		cur := root
		for cur.ParentID != "" {
			for _, x := range nodes {
				if x.ID == cur.ParentID {
					cur = x
				}
			}
		}
		seq := cnOrder(nodes, cur.ID)
		for i, id := range seq {
			fwd, back := id, id
			if i+1 < len(seq) {
				fwd = seq[i+1]
			}
			if i > 0 {
				back = seq[i-1]
			}
			if got := store.ChildNav(perm, id, 1); got != fwd {
				rt.Fatalf("forward from %s: got %s, want %s (seq %v)", id, got, fwd, seq)
			}
			if got := store.ChildNav(perm, id, -1); got != back {
				rt.Fatalf("back from %s: got %s, want %s (seq %v)", id, got, back, seq)
			}
			if i+1 < len(seq) {
				if got := store.ChildNav(perm, fwd, -1); got != id {
					rt.Fatalf("forward then back from %s: got %s", id, got)
				}
			}
		}
	})
}
