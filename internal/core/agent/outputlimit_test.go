package agent_test

import (
	"context"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
)

func TestOutputLimitFor(t *testing.T) {
	cases := []struct {
		name                    string
		ctx, out, measured, est int
		headroom                float64
		want                    int
	}{
		{"zero output uses fallback", 0, 0, 0, 0, 0, 32000},
		{"huge output is capped", 0, 1_000_000, 0, 0, 0, 256000},
		{"catalog limit", 200000, 8192, 0, 1000, 0.01, 8192},
		{"fitted to remaining room", 10000, 8000, 1000, 4000, 0, 10000 - 1000 - 4600},
		{"headroom reduces room", 10000, 8000, 0, 0, 0.01, 8000},
		{"floor", 10000, 8000, 9000, 5000, 0, 1024},
		{"unknown context", 0, 8000, 500000, 500000, 0.01, 8000},
	}
	for _, c := range cases {
		if got := agent.OutputLimitFor(c.ctx, c.out, c.measured, c.est, c.headroom); got != c.want {
			t.Errorf("%s: got %d want %d", c.name, got, c.want)
		}
	}
}

func TestTurnSetsMaxOutOnMainStep(t *testing.T) {
	p := fake.New(say("done"))
	r, _, _, _ := setup(t, p)
	in := prompt()
	in.Resolve = func() (agent.ResolvedModel, error) {
		return agent.ResolvedModel{Model: "fake/m", ContextLimit: 200000, OutputLimit: 8192}, nil
	}
	if _, err := r.Start(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	if got := p.Requests()[0].MaxOut; got != 8192 {
		t.Fatalf("MaxOut = %d", got)
	}
}

func TestTurnExplicitMaxOutWins(t *testing.T) {
	p := fake.New(say("done"))
	r, _, _, _ := setup(t, p)
	in := prompt()
	in.MaxOut = 777
	if _, err := r.Start(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	if got := p.Requests()[0].MaxOut; got != 777 {
		t.Fatalf("MaxOut = %d", got)
	}
}
func TestTurnOmitsMaxOutForOpenAI(t *testing.T) {
	p := fake.New(say("done"))
	r, _, _, _ := setup(t, p)
	in := prompt()
	in.Resolve = func() (agent.ResolvedModel, error) {
		return agent.ResolvedModel{Model: "openai/m", ContextLimit: 200000, OutputLimit: 8192}, nil
	}
	if _, err := r.Start(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	if got := p.Requests()[0].MaxOut; got != 0 {
		t.Fatalf("MaxOut = %d, want 0 for openai", got)
	}
}
