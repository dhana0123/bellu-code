package codegraph

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"math/rand"
	"sort"
)

// Leiden parameters fixed by Requirement 14.9.
const (
	leidenResolution = 1.0
	leidenSeed       = 42
	leidenMaxIter    = 10
	leidenTheta      = 0.01
)

// Cluster assigns every node to exactly one community using the Leiden
// algorithm on the undirected graph (modularity, resolution 1.0, seed 42, nodes
// in id order, at most 10 iterations). Edges are unweighted: duplicates and
// direction collapse to weight 1, self edges and edges with unknown endpoints
// are ignored. Isolated nodes are singletons. The returned map gives each node
// id its community id, "c-" plus the first 12 hex digits of the SHA256 of the
// smallest member id. The result depends only on the node and edge sets.
func Cluster(nodes []string, edges [][2]string) map[string]string {
	ids := append([]string(nil), nodes...)
	sort.Strings(ids)
	ids = dedupeSorted(ids)
	index := make(map[string]int, len(ids))
	for i, id := range ids {
		index[id] = i
	}

	type pair struct{ a, b int }
	seen := make(map[pair]struct{}, len(edges))
	var pairs []pair
	for _, e := range edges {
		a, okA := index[e[0]]
		b, okB := index[e[1]]
		if !okA || !okB || a == b {
			continue
		}
		if a > b {
			a, b = b, a
		}
		p := pair{a, b}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		pairs = append(pairs, p)
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].a != pairs[j].a {
			return pairs[i].a < pairs[j].a
		}
		return pairs[i].b < pairs[j].b
	})

	n := len(ids)
	g := newLGraph(n)
	for _, p := range pairs {
		g.addEdge(p.a, p.b, 1)
	}
	g.finish()

	rng := rand.New(rand.NewSource(leidenSeed))
	part := make([]int, n)
	for i := range part {
		part[i] = i
	}
	if g.m2 > 0 {
		for iter := 0; iter < leidenMaxIter; iter++ {
			next := leidenPass(g, part, rng)
			stable := samePartition(part, next)
			part = next
			if stable {
				break
			}
		}
	}

	// Smallest member per community: ids are sorted, so the first seen wins.
	smallest := make(map[int]string)
	for i, c := range part {
		if _, ok := smallest[c]; !ok {
			smallest[c] = ids[i]
		}
	}
	label := make(map[int]string, len(smallest))
	for c, id := range smallest {
		sum := sha256.Sum256([]byte(id))
		label[c] = "c-" + hex.EncodeToString(sum[:])[:12]
	}
	out := make(map[string]string, n)
	for i, id := range ids {
		out[id] = label[part[i]]
	}
	return out
}

func dedupeSorted(s []string) []string {
	if len(s) == 0 {
		return s
	}
	out := s[:1]
	for _, v := range s[1:] {
		if v != out[len(out)-1] {
			out = append(out, v)
		}
	}
	return out
}

// samePartition reports whether a and b group the nodes identically.
func samePartition(a, b []int) bool {
	ab := map[int]int{}
	ba := map[int]int{}
	for i := range a {
		if x, ok := ab[a[i]]; ok && x != b[i] {
			return false
		}
		if x, ok := ba[b[i]]; ok && x != a[i] {
			return false
		}
		ab[a[i]] = b[i]
		ba[b[i]] = a[i]
	}
	return true
}

type lNeighbor struct {
	to int
	w  float64
}

// lGraph is an undirected weighted graph with self-loop weights. Adjacency
// lists are sorted by neighbour index.
type lGraph struct {
	n    int
	adj  [][]lNeighbor
	loop []float64 // self-loop weight; counts twice in the degree
	deg  []float64
	m2   float64 // sum of degrees
}

func newLGraph(n int) *lGraph {
	return &lGraph{n: n, adj: make([][]lNeighbor, n), loop: make([]float64, n)}
}

func (g *lGraph) addEdge(a, b int, w float64) {
	g.adj[a] = append(g.adj[a], lNeighbor{b, w})
	g.adj[b] = append(g.adj[b], lNeighbor{a, w})
}

func (g *lGraph) finish() {
	g.deg = make([]float64, g.n)
	g.m2 = 0
	for v := 0; v < g.n; v++ {
		sort.Slice(g.adj[v], func(i, j int) bool { return g.adj[v][i].to < g.adj[v][j].to })
		d := 2 * g.loop[v]
		for _, nb := range g.adj[v] {
			d += nb.w
		}
		g.deg[v] = d
		g.m2 += d
	}
}

// leidenPass runs one full Leiden iteration (move, refine, aggregate until no
// further aggregation) starting from the given partition of g's nodes.
func leidenPass(g0 *lGraph, init []int, rng *rand.Rand) []int {
	g := g0
	part := compact(init)
	toCur := make([]int, g0.n)
	for i := range toCur {
		toCur[i] = i
	}
	for {
		moveNodes(g, part)
		part = compact(part)
		if countLabels(part) == g.n {
			break
		}
		refined := refine(g, part, rng)
		nr := countLabels(refined)
		if nr == g.n {
			break
		}
		agg, aggPart := aggregate(g, refined, part, nr)
		for i, c := range toCur {
			toCur[i] = refined[c]
		}
		g, part = agg, compact(aggPart)
	}
	out := make([]int, g0.n)
	for i, c := range toCur {
		out[i] = part[c]
	}
	return out
}

// compact relabels to 0..k-1 in order of first appearance.
func compact(p []int) []int {
	m := map[int]int{}
	out := make([]int, len(p))
	for i, c := range p {
		l, ok := m[c]
		if !ok {
			l = len(m)
			m[c] = l
		}
		out[i] = l
	}
	return out
}

func countLabels(p []int) int {
	max := -1
	for _, c := range p {
		if c > max {
			max = c
		}
	}
	return max + 1
}

// moveNodes is the local moving phase: nodes are visited from a queue seeded
// in index order and moved to the neighbouring community with the best
// modularity gain until the queue is empty.
func moveNodes(g *lGraph, part []int) {
	tot := make([]float64, g.n)
	for v, c := range part {
		tot[c] += g.deg[v]
	}
	queue := make([]int, 0, g.n)
	inQ := make([]bool, g.n)
	for v := 0; v < g.n; v++ {
		queue = append(queue, v)
		inQ[v] = true
	}
	wTo := make([]float64, g.n)
	for head := 0; head < len(queue); head++ {
		v := queue[head]
		inQ[v] = false
		cur := part[v]
		var touched []int
		for _, nb := range g.adj[v] {
			c := part[nb.to]
			if wTo[c] == 0 {
				touched = append(touched, c)
			}
			wTo[c] += nb.w
		}
		tot[cur] -= g.deg[v]
		gain := func(c int) float64 {
			return wTo[c] - leidenResolution*g.deg[v]*tot[c]/g.m2
		}
		best, bestGain := cur, gain(cur)
		for _, c := range touched {
			if gc := gain(c); gc > bestGain+1e-12 {
				best, bestGain = c, gc
			}
		}
		tot[best] += g.deg[v]
		for _, c := range touched {
			wTo[c] = 0
		}
		wTo[cur] = 0
		if best != cur {
			part[v] = best
			for _, nb := range g.adj[v] {
				if part[nb.to] != best && !inQ[nb.to] {
					inQ[nb.to] = true
					queue = append(queue, nb.to)
				}
			}
		}
	}
}

// refine splits each community into well-connected sub-communities. Every node
// starts as a singleton and may merge once into a well-connected refined
// community of the same parent community, chosen at random with probability
// proportional to exp(gain/theta) among non-negative gains.
func refine(g *lGraph, part []int, rng *rand.Rand) []int {
	ref := make([]int, g.n)
	rtot := make([]float64, g.n)
	rext := make([]float64, g.n)
	rsize := make([]int, g.n)
	ctot := make([]float64, countLabels(part))
	for v := 0; v < g.n; v++ {
		ref[v] = v
		rtot[v] = g.deg[v]
		rsize[v] = 1
		ctot[part[v]] += g.deg[v]
	}
	for v := 0; v < g.n; v++ {
		for _, nb := range g.adj[v] {
			if part[nb.to] == part[v] {
				rext[v] += nb.w
			}
		}
	}
	wTo := make([]float64, g.n)
	for v := 0; v < g.n; v++ {
		if rsize[ref[v]] != 1 {
			continue
		}
		s := part[v]
		if rext[v] < leidenResolution*g.deg[v]*(ctot[s]-g.deg[v])/g.m2-1e-12 {
			continue
		}
		var touched []int
		for _, nb := range g.adj[v] {
			if part[nb.to] != s {
				continue
			}
			r := ref[nb.to]
			if r == v {
				continue
			}
			if wTo[r] == 0 {
				touched = append(touched, r)
			}
			wTo[r] += nb.w
		}
		type cand struct {
			r    int
			gain float64
		}
		var cands []cand
		maxGain := 0.0
		for _, r := range touched {
			if rext[r] < leidenResolution*rtot[r]*(ctot[s]-rtot[r])/g.m2-1e-12 {
				continue
			}
			gn := wTo[r] - leidenResolution*g.deg[v]*rtot[r]/g.m2
			if gn >= 0 {
				cands = append(cands, cand{r, gn})
				if gn > maxGain {
					maxGain = gn
				}
			}
		}
		target := v
		if len(cands) > 0 {
			// The "stay" option has gain 0 and weight exp((0-max)/theta).
			weights := make([]float64, len(cands)+1)
			sum := math.Exp(-maxGain / leidenTheta)
			weights[0] = sum
			for i, c := range cands {
				weights[i+1] = math.Exp((c.gain - maxGain) / leidenTheta)
				sum += weights[i+1]
			}
			x := rng.Float64() * sum
			pick := len(weights) - 1
			for i, w := range weights {
				if x < w {
					pick = i
					break
				}
				x -= w
			}
			if pick > 0 {
				target = cands[pick-1].r
			}
		}
		if target != v {
			wvr := wTo[target]
			rext[target] = rext[target] + rext[v] - 2*wvr
			rtot[target] += g.deg[v]
			rtot[v] = 0
			rsize[target]++
			rsize[v]--
			ref[v] = target
		}
		for _, r := range touched {
			wTo[r] = 0
		}
	}
	return compact(ref)
}

// aggregate collapses each refined community into one node. The new node's
// initial community is the move-phase community of its members.
func aggregate(g *lGraph, refined, part []int, nr int) (*lGraph, []int) {
	agg := newLGraph(nr)
	aggPart := make([]int, nr)
	acc := make([]map[int]float64, nr)
	for v := 0; v < g.n; v++ {
		a := refined[v]
		aggPart[a] = part[v]
		agg.loop[a] += g.loop[v]
		for _, nb := range g.adj[v] {
			b := refined[nb.to]
			if a == b {
				agg.loop[a] += nb.w / 2
				continue
			}
			if acc[a] == nil {
				acc[a] = map[int]float64{}
			}
			acc[a][b] += nb.w
		}
	}
	for a := 0; a < nr; a++ {
		keys := make([]int, 0, len(acc[a]))
		for b := range acc[a] {
			keys = append(keys, b)
		}
		sort.Ints(keys)
		for _, b := range keys {
			agg.adj[a] = append(agg.adj[a], lNeighbor{b, acc[a][b]})
		}
	}
	agg.finish()
	return agg, aggPart
}
