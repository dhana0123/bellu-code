package timeline

// Fenwick is a binary indexed tree over non-negative row heights. It gives
// prefix sums and point updates in O(log n).
type Fenwick struct {
	tree []int
	vals []int
}

// NewFenwick builds a tree from heights in O(n).
func NewFenwick(heights []int) *Fenwick {
	n := len(heights)
	f := &Fenwick{tree: make([]int, n+1), vals: append([]int(nil), heights...)}
	for i, h := range heights {
		f.tree[i+1] += h
		if j := (i + 1) + ((i + 1) & -(i + 1)); j <= n {
			f.tree[j] += f.tree[i+1]
		}
	}
	return f
}

// Len is the number of rows.
func (f *Fenwick) Len() int { return len(f.vals) }

// Get returns the height at index i.
func (f *Fenwick) Get(i int) int { return f.vals[i] }

// Set changes the height at index i.
func (f *Fenwick) Set(i, h int) {
	if h < 0 {
		h = 0
	}
	d := h - f.vals[i]
	if d == 0 {
		return
	}
	f.vals[i] = h
	for j := i + 1; j < len(f.tree); j += j & -j {
		f.tree[j] += d
	}
}

// Prefix returns the sum of the first n heights (n is clamped to [0, Len]).
func (f *Fenwick) Prefix(n int) int {
	if n > len(f.vals) {
		n = len(f.vals)
	}
	s := 0
	for ; n > 0; n -= n & -n {
		s += f.tree[n]
	}
	return s
}

// Total is the sum of all heights.
func (f *Fenwick) Total() int { return f.Prefix(len(f.vals)) }

// Locate returns the index of the row that contains line offset off and the
// line within that row. Zero-height rows are skipped. It reports false when
// off is outside [0, Total).
func (f *Fenwick) Locate(off int) (idx, line int, ok bool) {
	if off < 0 || off >= f.Total() {
		return 0, 0, false
	}
	pos := 0
	step := 1
	for step*2 <= len(f.vals) {
		step *= 2
	}
	rem := off
	for ; step > 0; step >>= 1 {
		if n := pos + step; n <= len(f.vals) && f.tree[n] <= rem {
			pos = n
			rem -= f.tree[n]
		}
	}
	return pos, rem, true
}
