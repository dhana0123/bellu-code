// Package setup derives the first-run setup status from live state and the
// stored user choices. It has no HTTP dependency.
package setup

import (
	"context"
	"errors"

	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/vulnsource"
)

// ErrNoProvider is returned by Finish when no provider is connected.
var ErrNoProvider = errors.New("setup: no provider connected")

// Store is the stored part of setup (implemented by *session.Store).
type Store interface {
	SetupState(ctx context.Context) (session.SetupState, error)
	SkipIntel(ctx context.Context) (session.SetupState, error)
	Finish(ctx context.Context) (session.SetupState, error)
	Dismiss(ctx context.Context) (session.SetupState, error)
}

// Status is the setup status returned by every read and mutation.
type Status struct {
	Steps struct {
		Provider bool `json:"provider"`
		Intel    bool `json:"intel"` // signed in, own graph, or skipped
		Project  bool `json:"project"`
	} `json:"steps"`
	Done      int `json:"done"`
	Providers int `json:"providers"`
	Projects  int `json:"projects"`
	Intel     struct {
		State   string `json:"state"` // signed_out | connected | revoked
		Email   string `json:"email,omitempty"`
		Skipped bool   `json:"skipped"`
	} `json:"intel"`
	OwnGraph      bool              `json:"own_graph"`
	Finished      bool              `json:"finished"`
	Dismissed     bool              `json:"dismissed"`
	Source        vulnsource.Active `json:"source"`
	OnlineLookups bool              `json:"online_lookups"`
}

// Service computes setup status. All fields are required except where noted.
type Service struct {
	Store              Store
	ProvidersConnected func(ctx context.Context) (int, error)
	ProjectCount       func(ctx context.Context) (int, error)
	Intel              func(ctx context.Context) (state, email string)
	OwnGraphConfigured func(ctx context.Context) bool
	Source             func(ctx context.Context) vulnsource.Active
	OnlineLookups      func() bool
}

// Status derives the flags from live state on every call.
func (s *Service) Status(ctx context.Context) (Status, error) {
	st, err := s.Store.SetupState(ctx)
	if err != nil {
		return Status{}, err
	}
	return s.build(ctx, st)
}

// Finish records completion. It returns ErrNoProvider when no provider is connected.
func (s *Service) Finish(ctx context.Context) (Status, error) {
	n, err := s.ProvidersConnected(ctx)
	if err != nil {
		return Status{}, err
	}
	if n == 0 {
		return Status{}, ErrNoProvider
	}
	return s.mutate(ctx, s.Store.Finish)
}

// SkipIntel records that the user continues without Intel.
func (s *Service) SkipIntel(ctx context.Context) (Status, error) {
	return s.mutate(ctx, s.Store.SkipIntel)
}

// Dismiss records that the user dismissed the setup card.
func (s *Service) Dismiss(ctx context.Context) (Status, error) {
	return s.mutate(ctx, s.Store.Dismiss)
}

func (s *Service) mutate(ctx context.Context, f func(context.Context) (session.SetupState, error)) (Status, error) {
	if _, err := f(ctx); err != nil {
		return Status{}, err
	}
	return s.Status(ctx)
}

func (s *Service) build(ctx context.Context, st session.SetupState) (Status, error) {
	var out Status
	providers, err := s.ProvidersConnected(ctx)
	if err != nil {
		return Status{}, err
	}
	projects, err := s.ProjectCount(ctx)
	if err != nil {
		return Status{}, err
	}
	state, email := s.Intel(ctx)
	if state == "" {
		state = "signed_out"
	}
	out.Providers, out.Projects = providers, projects
	out.Intel.State, out.Intel.Email, out.Intel.Skipped = state, email, st.IntelSkipped
	out.OwnGraph = s.OwnGraphConfigured(ctx)
	out.Finished, out.Dismissed = st.FinishedAt != 0, st.DismissedAt != 0
	out.Source = s.Source(ctx)
	out.OnlineLookups = s.OnlineLookups()
	out.Steps.Provider = providers > 0
	out.Steps.Intel = state == "connected" || out.OwnGraph || st.IntelSkipped
	out.Steps.Project = projects > 0
	for _, b := range []bool{out.Steps.Provider, out.Steps.Intel, out.Steps.Project} {
		if b {
			out.Done++
		}
	}
	return out, nil
}
