package codegraph

// Feature: bellu-code-clean-rebuild, Property 34: Communities partition the graph
//
// For any build, every file and symbol entity has exactly one in_community
// relation, every community entity has at least one member, and the
// assignment is identical across repeated builds.
//
// **Validates: Requirements 14.9**

import (
	"fmt"
	"os"
	"sort"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/graph/batch"
	"github.com/dhana0123/bellu-code/internal/graph/identity"
	"github.com/dhana0123/bellu-code/internal/graph/schema/codeschema"
)

// communityAssignment maps every member id to its community id and checks
// the partition rules of one batch.
func communityAssignment(t *rapid.T, b batch.Batch) map[string]string {
	members := map[string]bool{}
	communities := map[string]bool{}
	for _, e := range b.Entities {
		hid, err := identity.Hash(e.Type, e.Identity)
		if err != nil {
			t.Fatal(err)
		}
		switch e.Type {
		case codeschema.KindFile, codeschema.KindSymbol:
			members[string(hid)] = true
		case codeschema.KindCommunity:
			communities[string(hid)] = true
		}
	}
	assign := map[string]string{}
	used := map[string]int{}
	for _, r := range b.Relations {
		if r.Type != codeschema.RelInCommunity {
			continue
		}
		if !members[r.From] {
			t.Fatalf("in_community from %s is not a file or symbol", r.From)
		}
		if !communities[r.To] {
			t.Fatalf("in_community to %s is not a community", r.To)
		}
		if prev, dup := assign[r.From]; dup {
			t.Fatalf("%s is in communities %s and %s", r.From, prev, r.To)
		}
		assign[r.From] = r.To
		used[r.To]++
	}
	if len(assign) != len(members) {
		t.Fatalf("%d members, %d in_community relations", len(members), len(assign))
	}
	for c := range communities {
		if used[c] == 0 {
			t.Fatalf("community %s has no members", c)
		}
	}
	return assign
}

func TestPropertyCommunitiesPartitionTheGraph(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		r := genRepoGen(genRepoOpts{Junk: true}).Draw(rt, "repo")
		root := writeGenRepo(rt, r)
		defer os.RemoveAll(root)

		first, _ := buildBatch(rt, root, "")
		second, _ := buildBatch(rt, root, "")
		a := communityAssignment(rt, first)
		b := communityAssignment(rt, second)

		// Repeated builds assign identically.
		if len(a) != len(b) {
			rt.Fatalf("assignment sizes differ: %d vs %d", len(a), len(b))
		}
		var diff []string
		for k, v := range a {
			if b[k] != v {
				diff = append(diff, fmt.Sprintf("%s: %s vs %s", k, v, b[k]))
			}
		}
		sort.Strings(diff)
		if len(diff) > 0 {
			rt.Fatalf("assignments differ: %v", diff)
		}
	})
}
