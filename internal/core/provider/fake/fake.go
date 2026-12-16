// Package fake is a scripted provider for tests. It replays parts from a
// fixture and sends no network requests.
package fake

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"os"
	"sync"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// ID is the provider id of the fake provider.
const ID = "fake"

// Turn is the script for one Stream call: parts in order, then either the
// error (when set) or a final Finish.
type Turn struct {
	Parts []provider.Part
	Err   *provider.Error
}

// Provider replays its turns one per Stream call. When the turns run out,
// the last turn repeats.
type Provider struct {
	mu    sync.Mutex
	turns []Turn
	next  int
	reqs  []provider.Request
}

// New returns a fake provider that replays turns.
func New(turns ...Turn) *Provider { return &Provider{turns: turns} }

func (*Provider) ID() string             { return ID }
func (*Provider) NeedsCredentials() bool { return false }

// Requests returns the requests received so far.
func (p *Provider) Requests() []provider.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]provider.Request(nil), p.reqs...)
}

// Stream replays the next scripted turn. A turn without a Finish part gets
// Finish{stop} appended unless it carries an error.
func (p *Provider) Stream(ctx context.Context, req provider.Request) iter.Seq2[provider.Part, error] {
	p.mu.Lock()
	p.reqs = append(p.reqs, req)
	var turn Turn
	if len(p.turns) > 0 {
		i := p.next
		if i >= len(p.turns) {
			i = len(p.turns) - 1
		} else {
			p.next++
		}
		turn = p.turns[i]
	}
	p.mu.Unlock()

	return func(yield func(provider.Part, error) bool) {
		finished := false
		for _, part := range turn.Parts {
			if err := ctx.Err(); err != nil {
				yield(nil, err)
				return
			}
			if _, ok := part.(provider.Finish); ok {
				finished = true
			}
			if !yield(part, nil) {
				return
			}
			if finished {
				return
			}
		}
		if turn.Err != nil {
			e := *turn.Err
			if e.Provider == "" {
				e.Provider = ID
			}
			if e.Model == "" {
				e.Model = req.Model
			}
			yield(nil, &e)
			return
		}
		if err := ctx.Err(); err != nil {
			yield(nil, err)
			return
		}
		yield(provider.Finish{Reason: provider.FinishStop}, nil)
	}
}

// Fixture is the JSON form of a script:
//
//	{"turns":[{"parts":[{"type":"text","text":"hi"},
//	  {"type":"tool_call","id":"c1","name":"read","arguments":{"path":"a"}},
//	  {"type":"finish","reason":"tool_calls","input_tokens":3,"output_tokens":1}]},
//	  {"error":{"kind":"rate_limit","status":429,"message":"slow down"}}]}
type Fixture struct {
	Turns []struct {
		Parts []fixturePart `json:"parts"`
		Error *struct {
			Kind    provider.ErrKind `json:"kind"`
			Status  int              `json:"status"`
			Message string           `json:"message"`
		} `json:"error"`
	} `json:"turns"`
}

type fixturePart struct {
	Type         string          `json:"type"`
	Text         string          `json:"text"`
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Arguments    json.RawMessage `json:"arguments"`
	Reason       string          `json:"reason"`
	InputTokens  int             `json:"input_tokens"`
	OutputTokens int             `json:"output_tokens"`
}

// Parse builds a provider from fixture JSON.
func Parse(data []byte) (*Provider, error) {
	var fx Fixture
	if err := json.Unmarshal(data, &fx); err != nil {
		return nil, fmt.Errorf("fake: parse fixture: %w", err)
	}
	turns := make([]Turn, 0, len(fx.Turns))
	for ti, t := range fx.Turns {
		var turn Turn
		for pi, fp := range t.Parts {
			part, err := fp.part()
			if err != nil {
				return nil, fmt.Errorf("fake: turn %d part %d: %w", ti, pi, err)
			}
			turn.Parts = append(turn.Parts, part)
		}
		if t.Error != nil {
			turn.Err = provider.NewError(ID, "", t.Error.Status, t.Error.Kind, t.Error.Message)
		}
		turns = append(turns, turn)
	}
	return New(turns...), nil
}

// Load reads a fixture file.
func Load(path string) (*Provider, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

func (fp fixturePart) part() (provider.Part, error) {
	switch fp.Type {
	case "text":
		return provider.TextDelta{Text: fp.Text}, nil
	case "reasoning":
		return provider.ReasoningDelta{Text: fp.Text}, nil
	case "tool_call":
		args := []byte(fp.Arguments)
		if len(args) == 0 {
			args = []byte("{}")
		}
		return provider.ToolCall{ID: fp.ID, Name: fp.Name, Arguments: args}, nil
	case "usage":
		return provider.Usage{InputTokens: fp.InputTokens, OutputTokens: fp.OutputTokens}, nil
	case "finish":
		r := provider.FinishReason(fp.Reason)
		if r == "" {
			r = provider.FinishStop
		}
		return provider.Finish{Reason: r, InputTokens: fp.InputTokens, OutputTokens: fp.OutputTokens}, nil
	}
	return nil, fmt.Errorf("unknown part type %q", fp.Type)
}
