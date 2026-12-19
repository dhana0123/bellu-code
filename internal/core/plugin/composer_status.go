package plugin

import (
	"context"
	"sort"
	"sync"
	"time"
)

const (
	// ComposerStatusTimeout is how long one plugin has to answer composer/status.
	ComposerStatusTimeout = time.Second
	// ComposerStatusMaxItems is the most items kept per plugin.
	ComposerStatusMaxItems = 3
	// ComposerStatusMaxText is the most characters of one item text.
	ComposerStatusMaxText = 40
)

// StatusItem is one entry a plugin shows in the Composer footer.
type StatusItem struct {
	Plugin   string `json:"plugin" jsonschema:"Name of the plugin that reported the item"`
	ID       string `json:"id" jsonschema:"Plugin-chosen identifier of the item"`
	Text     string `json:"text" jsonschema:"Text to show, at most 40 characters"`
	Severity string `json:"severity" jsonschema:"info, warning or error"`
}

// statusSource is one plugin's composer/status call.
type statusSource struct {
	name  string
	fetch func(ctx context.Context) ([]StatusItem, error)
}

// ComposerStatus asks every running plugin that opted in for its footer
// items. A plugin that errors or does not answer within one second is left
// out and logged. Each plugin keeps at most 3 items of at most 40 characters.
func (m *Manager) ComposerStatus(ctx context.Context, sessionID, dir string) []StatusItem {
	m.mu.Lock()
	var srcs []statusSource
	for name, p := range m.procs {
		if p.conn == nil || !p.composer || p.status.Status != StateRunning {
			continue
		}
		c := p.conn
		srcs = append(srcs, statusSource{name: name, fetch: func(ctx context.Context) ([]StatusItem, error) {
			var res ComposerStatusResult
			err := c.Call(ctx, "composer/status", ComposerStatusParams{SessionID: sessionID, Dir: dir}, &res)
			return res.Items, err
		}})
	}
	m.mu.Unlock()
	return aggregateStatus(ctx, ComposerStatusTimeout, srcs, m.logf)
}

// aggregateStatus runs the sources in parallel, each under timeout, and
// returns the items of those that answered, sorted by plugin name. Items are
// capped, truncated and stamped with the plugin name and a valid severity.
func aggregateStatus(ctx context.Context, timeout time.Duration, srcs []statusSource, logf func(string, ...any)) []StatusItem {
	results := make([][]StatusItem, len(srcs))
	var wg sync.WaitGroup
	for i, s := range srcs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			type answer struct {
				items []StatusItem
				err   error
			}
			ch := make(chan answer, 1)
			go func() {
				items, err := s.fetch(cctx)
				ch <- answer{items, err}
			}()
			select {
			case a := <-ch:
				if a.err != nil {
					logf("plugin %s: composer/status: %v", s.name, a.err)
					return
				}
				results[i] = normalizeStatus(s.name, a.items)
			case <-cctx.Done():
				logf("plugin %s: composer/status: %v", s.name, cctx.Err())
			}
		}()
	}
	wg.Wait()
	idx := make([]int, len(srcs))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return srcs[idx[a]].name < srcs[idx[b]].name })
	out := []StatusItem{}
	for _, i := range idx {
		out = append(out, results[i]...)
	}
	return out
}

func normalizeStatus(name string, items []StatusItem) []StatusItem {
	if len(items) > ComposerStatusMaxItems {
		items = items[:ComposerStatusMaxItems]
	}
	out := make([]StatusItem, 0, len(items))
	for _, it := range items {
		it.Plugin = name
		if r := []rune(it.Text); len(r) > ComposerStatusMaxText {
			it.Text = string(r[:ComposerStatusMaxText])
		}
		switch it.Severity {
		case "info", "warning", "error":
		default:
			it.Severity = "info"
		}
		out = append(out, it)
	}
	return out
}
