package codegraph

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/rand"
	"reflect"
	"testing"
	"testing/quick"
)

func communityOf(id string) string {
	sum := sha256.Sum256([]byte(id))
	return "c-" + hex.EncodeToString(sum[:])[:12]
}

func clique(prefix string, n int) ([]string, [][2]string) {
	var nodes []string
	var edges [][2]string
	for i := 0; i < n; i++ {
		nodes = append(nodes, fmt.Sprintf("%s%02d", prefix, i))
	}
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			edges = append(edges, [2]string{nodes[i], nodes[j]})
		}
	}
	return nodes, edges
}

func TestClusterSeparatesCliquesAndKeepsSingletons(t *testing.T) {
	a, ea := clique("a", 6)
	b, eb := clique("b", 6)
	nodes := append(append(append([]string{}, a...), b...), "z-isolated")
	edges := append(append(ea, eb...), [2]string{"a00", "b00"})
	got := Cluster(nodes, edges)

	for _, n := range a {
		if got[n] != communityOf("a00") {
			t.Fatalf("%s in %s, want %s", n, got[n], communityOf("a00"))
		}
	}
	for _, n := range b {
		if got[n] != communityOf("b00") {
			t.Fatalf("%s in %s, want %s", n, got[n], communityOf("b00"))
		}
	}
	if got["z-isolated"] != communityOf("z-isolated") {
		t.Fatalf("isolated node not a singleton: %s", got["z-isolated"])
	}
}

func TestClusterEmptyAndIgnoredEdges(t *testing.T) {
	if got := Cluster(nil, nil); len(got) != 0 {
		t.Fatalf("empty input gave %v", got)
	}
	got := Cluster([]string{"x", "y"}, [][2]string{{"x", "x"}, {"x", "missing"}})
	if got["x"] == got["y"] {
		t.Fatalf("unconnected nodes share a community")
	}
}

// Property: every node gets exactly one community, the community id derives
// from its smallest member, and the result ignores input order.
func TestClusterProperties(t *testing.T) {
	f := func(seed int64, nn uint8, ne uint8) bool {
		r := rand.New(rand.NewSource(seed))
		n := int(nn)%30 + 1
		nodes := make([]string, n)
		for i := range nodes {
			nodes[i] = fmt.Sprintf("n%03d", i)
		}
		var edges [][2]string
		for i := 0; i < int(ne)%80; i++ {
			edges = append(edges, [2]string{nodes[r.Intn(n)], nodes[r.Intn(n)]})
		}
		got := Cluster(nodes, edges)
		if len(got) != n {
			return false
		}
		smallest := map[string]string{}
		for _, id := range nodes { // already sorted
			if _, ok := smallest[got[id]]; !ok {
				smallest[got[id]] = id
			}
		}
		for c, id := range smallest {
			if c != communityOf(id) {
				return false
			}
		}
		sn := append([]string(nil), nodes...)
		se := append([][2]string(nil), edges...)
		r.Shuffle(len(sn), func(i, j int) { sn[i], sn[j] = sn[j], sn[i] })
		r.Shuffle(len(se), func(i, j int) { se[i], se[j] = se[j], se[i] })
		return reflect.DeepEqual(got, Cluster(sn, se))
	}
	if err := quick.Check(f, &quick.Config{MaxCount: 200}); err != nil {
		t.Fatal(err)
	}
}
