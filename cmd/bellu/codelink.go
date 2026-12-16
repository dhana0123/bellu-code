package main

import (
	"context"
	"sort"
	"sync"

	"github.com/dhana0123/bellu-code/internal/codelink"
	"github.com/dhana0123/bellu-code/internal/findings"
	"github.com/dhana0123/bellu-code/internal/graph"
)

// codeLinks remembers the repositories the code graph was built for and
// refreshes their codelink batch after each build and each findings
// projection (Requirements 14.14, 14.15).
type codeLinks struct {
	mu    sync.Mutex
	roots map[string]bool
}

func (c *codeLinks) add(root string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.roots == nil {
		c.roots = map[string]bool{}
	}
	c.roots[root] = true
}

func (c *codeLinks) run(ctx context.Context, eng graph.Engine, src codelink.FindingSource, logger interface{ Println(...any) }) {
	if eng == nil {
		return
	}
	c.mu.Lock()
	roots := make([]string, 0, len(c.roots))
	for r := range c.roots {
		roots = append(roots, r)
	}
	c.mu.Unlock()
	sort.Strings(roots)
	for _, r := range roots {
		if _, err := codelink.Link(ctx, eng, src, codelink.Request{Root: r}); err != nil && ctx.Err() == nil {
			logger.Println("warning: code links:", r+":", err)
		}
	}
}

// findingSource returns the findings store, or nil when findings are off.
func (w *findingsWiring) findingSource() codelink.FindingSource {
	if w == nil {
		return nil
	}
	var _ codelink.FindingSource = (*findings.Store)(nil)
	return w.store
}
