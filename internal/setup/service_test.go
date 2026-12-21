package setup

import (
	"context"
	"errors"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/vulnsource"
)

type fakeStore struct {
	st  session.SetupState
	err error
}

func (f *fakeStore) SetupState(context.Context) (session.SetupState, error) { return f.st, f.err }
func (f *fakeStore) SkipIntel(context.Context) (session.SetupState, error) {
	f.st.IntelSkipped = true
	return f.st, f.err
}
func (f *fakeStore) Finish(context.Context) (session.SetupState, error) {
	f.st.FinishedAt = 1
	return f.st, f.err
}
func (f *fakeStore) Dismiss(context.Context) (session.SetupState, error) {
	f.st.DismissedAt = 1
	return f.st, f.err
}

func newSvc(st *fakeStore, providers, projects int, intel string, graph bool) *Service {
	return &Service{
		Store:              st,
		ProvidersConnected: func(context.Context) (int, error) { return providers, nil },
		ProjectCount:       func(context.Context) (int, error) { return projects, nil },
		Intel:              func(context.Context) (string, string) { return intel, "a@b.c" },
		OwnGraphConfigured: func(context.Context) bool { return graph },
		Source:             func(context.Context) vulnsource.Active { return vulnsource.Active{Label: "x"} },
		OnlineLookups:      func() bool { return true },
	}
}

func TestStatusDerivesSteps(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name          string
		st            session.SetupState
		prov, proj    int
		intel         string
		graph         bool
		wantDone      int
		wantIntelStep bool
	}{
		{"empty", session.SetupState{}, 0, 0, "signed_out", false, 0, false},
		{"connected", session.SetupState{}, 1, 1, "connected", false, 3, true},
		{"graph", session.SetupState{}, 2, 0, "revoked", true, 2, true},
		{"skipped", session.SetupState{IntelSkipped: true}, 0, 0, "signed_out", false, 1, true},
	}
	for _, c := range cases {
		got, err := newSvc(&fakeStore{st: c.st}, c.prov, c.proj, c.intel, c.graph).Status(ctx)
		if err != nil {
			t.Fatal(c.name, err)
		}
		if got.Done != c.wantDone || got.Steps.Intel != c.wantIntelStep {
			t.Errorf("%s: done=%d intel=%v", c.name, got.Done, got.Steps.Intel)
		}
	}
}

func TestFinishRequiresProvider(t *testing.T) {
	ctx := context.Background()
	fs := &fakeStore{}
	if _, err := newSvc(fs, 0, 0, "signed_out", false).Finish(ctx); !errors.Is(err, ErrNoProvider) {
		t.Fatalf("err=%v", err)
	}
	if fs.st.FinishedAt != 0 {
		t.Fatal("finish stored without provider")
	}
	got, err := newSvc(fs, 1, 0, "signed_out", false).Finish(ctx)
	if err != nil || !got.Finished {
		t.Fatalf("got=%+v err=%v", got, err)
	}
}

func TestSkipAndDismissReturnFreshStatus(t *testing.T) {
	ctx := context.Background()
	s := newSvc(&fakeStore{}, 0, 0, "signed_out", false)
	got, err := s.SkipIntel(ctx)
	if err != nil || !got.Intel.Skipped || !got.Steps.Intel {
		t.Fatalf("%+v %v", got, err)
	}
	got, err = s.Dismiss(ctx)
	if err != nil || !got.Dismissed {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestStoreErrorPropagates(t *testing.T) {
	boom := errors.New("boom")
	if _, err := newSvc(&fakeStore{err: boom}, 1, 1, "connected", false).Status(context.Background()); !errors.Is(err, boom) {
		t.Fatal(err)
	}
}
