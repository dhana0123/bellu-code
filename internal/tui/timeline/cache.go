package timeline

import "container/list"

// DefaultCacheRows is the default number of rendered rows the cache keeps.
const DefaultCacheRows = 400

// CacheKey identifies one rendering of a row.
type CacheKey struct {
	RowID   string
	Version int
	Width   int
	ThemeID string
	Flags   ExpandFlags
}

// RenderFunc renders a row to lines at the given width. It is injected so the
// cache does not depend on the Markdown, diff or tool renderers.
type RenderFunc func(row Row, width int, themeID string, flags ExpandFlags) []string

// RenderCache is an LRU cache of rendered rows. It is not safe for concurrent
// use; the UI goroutine owns it.
type RenderCache struct {
	max   int
	ll    *list.List
	items map[CacheKey]*list.Element
	// byRow lets InvalidateRow drop every entry of one row.
	byRow map[string]map[CacheKey]struct{}
}

type cacheEntry struct {
	key   CacheKey
	lines []string
}

// NewRenderCache returns a cache holding at most max rows (default when <= 0).
func NewRenderCache(max int) *RenderCache {
	if max <= 0 {
		max = DefaultCacheRows
	}
	return &RenderCache{max: max, ll: list.New(), items: map[CacheKey]*list.Element{}, byRow: map[string]map[CacheKey]struct{}{}}
}

// Len is the number of cached rows.
func (c *RenderCache) Len() int { return c.ll.Len() }

// Get returns the cached lines and marks the entry most recently used.
func (c *RenderCache) Get(k CacheKey) ([]string, bool) {
	e, ok := c.items[k]
	if !ok {
		return nil, false
	}
	c.ll.MoveToFront(e)
	return e.Value.(*cacheEntry).lines, true
}

// Put stores lines under k, evicting the least recently used rows.
func (c *RenderCache) Put(k CacheKey, lines []string) {
	if e, ok := c.items[k]; ok {
		e.Value.(*cacheEntry).lines = lines
		c.ll.MoveToFront(e)
		return
	}
	c.items[k] = c.ll.PushFront(&cacheEntry{key: k, lines: lines})
	if c.byRow[k.RowID] == nil {
		c.byRow[k.RowID] = map[CacheKey]struct{}{}
	}
	c.byRow[k.RowID][k] = struct{}{}
	for c.ll.Len() > c.max {
		c.remove(c.ll.Back())
	}
}

// InvalidateRow drops every cached rendering of one row.
func (c *RenderCache) InvalidateRow(id string) {
	for k := range c.byRow[id] {
		c.remove(c.items[k])
	}
}

func (c *RenderCache) remove(e *list.Element) {
	if e == nil {
		return
	}
	k := e.Value.(*cacheEntry).key
	c.ll.Remove(e)
	delete(c.items, k)
	if m := c.byRow[k.RowID]; m != nil {
		delete(m, k)
		if len(m) == 0 {
			delete(c.byRow, k.RowID)
		}
	}
}

// Render returns the lines of row, calling fn only on a cache miss.
func (c *RenderCache) Render(fn RenderFunc, row Row, width int, themeID string, flags ExpandFlags) []string {
	k := CacheKey{RowID: row.ID, Version: row.Version, Width: width, ThemeID: themeID, Flags: flags}
	if lines, ok := c.Get(k); ok {
		return lines
	}
	lines := fn(row, width, themeID, flags)
	c.Put(k, lines)
	return lines
}
