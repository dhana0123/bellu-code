package permission

import (
	"context"
	"sync"
	"time"
)

// memRules keeps saved approvals in memory. It is the store of a Manager
// without a persistent one, so they last until the process ends.
type memRules struct {
	mu    sync.Mutex
	rules []Rule
}

func newMemRules() *memRules { return &memRules{} }

func (s *memRules) ListRules(_ context.Context, projectID string) ([]Rule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Rule{}
	for _, r := range s.rules {
		if projectID == "" || r.ProjectID == projectID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *memRules) AddRules(_ context.Context, projectID, tool string, patterns []string) ([]Rule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UnixMilli()
	var out []Rule
	for _, p := range patterns {
		found := false
		for _, r := range s.rules {
			if r.ProjectID == projectID && r.Tool == tool && r.Pattern == p {
				out, found = append(out, r), true
				break
			}
		}
		if !found {
			r := Rule{ID: newPrefixedID("prl_"), ProjectID: projectID, Tool: tool, Pattern: p, TimeCreated: now, TimeUpdated: now}
			s.rules = append(s.rules, r)
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *memRules) UpdateRule(_ context.Context, id string, tool, pattern *string) (Rule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, r := range s.rules {
		if r.ID != id {
			continue
		}
		if tool != nil {
			r.Tool = *tool
		}
		if pattern != nil {
			r.Pattern = *pattern
		}
		for _, o := range s.rules {
			if o.ID != id && o.ProjectID == r.ProjectID && o.Tool == r.Tool && o.Pattern == r.Pattern {
				return Rule{}, ErrConflict
			}
		}
		r.TimeUpdated = time.Now().UnixMilli()
		s.rules[i] = r
		return r, nil
	}
	return Rule{}, ErrNotFound
}

func (s *memRules) DeleteRule(_ context.Context, id string) (Rule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, r := range s.rules {
		if r.ID == id {
			s.rules = append(s.rules[:i], s.rules[i+1:]...)
			return r, nil
		}
	}
	return Rule{}, ErrNotFound
}
