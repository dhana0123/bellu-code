package bskgcache

import (
	"sort"
	"sync"
)

// item is one queued package: a versionless purl and every graph entity
// (package or dependency) that carries it.
type item struct {
	purl     string
	entities map[string]bool
}

// queue holds pending lookups, deduplicated by versionless purl. Adding a purl
// that is already queued only merges the entity IDs.
type queue struct {
	mu    sync.Mutex
	items map[string]*item
}

func newQueue() *queue { return &queue{items: map[string]*item{}} }

// add queues purl for entityID. It returns true when purl was not queued yet.
func (q *queue) add(purl, entityID string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	it, ok := q.items[purl]
	if !ok {
		it = &item{purl: purl, entities: map[string]bool{}}
		q.items[purl] = it
	}
	if entityID != "" {
		it.entities[entityID] = true
	}
	return !ok
}

// take removes and returns at most n items in purl order.
func (q *queue) take(n int) []*item {
	q.mu.Lock()
	defer q.mu.Unlock()
	keys := make([]string, 0, len(q.items))
	for k := range q.items {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if n > 0 && len(keys) > n {
		keys = keys[:n]
	}
	out := make([]*item, 0, len(keys))
	for _, k := range keys {
		out = append(out, q.items[k])
		delete(q.items, k)
	}
	return out
}

func (q *queue) len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items)
}

// ids returns the entity IDs of it in sorted order.
func (it *item) ids() []string {
	out := make([]string, 0, len(it.entities))
	for id := range it.entities {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}
