package permission

import (
	"context"
	"errors"

	"github.com/dhana0123/bellu-code/internal/core/session"
)

// FromStore adapts the session store's saved-rule table to a RuleStore.
func FromStore(st *session.Store) RuleStore { return sqlRules{st} }

type sqlRules struct{ st *session.Store }

func toRule(r session.Rule) Rule {
	return Rule{ID: r.ID, ProjectID: r.ProjectID, Tool: r.Tool, Pattern: r.Pattern, TimeCreated: r.TimeCreated, TimeUpdated: r.TimeUpdated}
}

func mapErr(err error) error {
	switch {
	case errors.Is(err, session.ErrNotFound):
		return ErrNotFound
	case errors.Is(err, session.ErrConflict):
		return ErrConflict
	case errors.Is(err, session.ErrInvalid):
		return ErrBadValue
	}
	return err
}

func (s sqlRules) ListRules(ctx context.Context, projectID string) ([]Rule, error) {
	rs, err := s.st.ListRules(ctx, projectID)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]Rule, len(rs))
	for i, r := range rs {
		out[i] = toRule(r)
	}
	return out, nil
}

func (s sqlRules) AddRules(ctx context.Context, projectID, tool string, patterns []string) ([]Rule, error) {
	rs, err := s.st.AddRules(ctx, projectID, tool, patterns)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]Rule, len(rs))
	for i, r := range rs {
		out[i] = toRule(r)
	}
	return out, nil
}

func (s sqlRules) UpdateRule(ctx context.Context, id string, tool, pattern *string) (Rule, error) {
	r, err := s.st.UpdateRule(ctx, id, tool, pattern)
	if err != nil {
		return Rule{}, mapErr(err)
	}
	return toRule(r), nil
}

func (s sqlRules) DeleteRule(ctx context.Context, id string) (Rule, error) {
	r, err := s.st.DeleteRule(ctx, id)
	if err != nil {
		return Rule{}, mapErr(err)
	}
	return toRule(r), nil
}
