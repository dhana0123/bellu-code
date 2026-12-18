package plugin

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"iter"
	"sync"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// streamBuffer is how many parts may wait between the plugin and the turn.
const streamBuffer = 256

// pluginProvider is a model provider a plugin serves. It stays registered
// once added; it is usable only while a running plugin offers its id.
type pluginProvider struct {
	m  *Manager
	id string
}

var (
	_ provider.Provider   = (*pluginProvider)(nil)
	_ provider.Configured = (*pluginProvider)(nil)
)

func (p *pluginProvider) ID() string             { return p.id }
func (p *pluginProvider) NeedsCredentials() bool { return false }

// Configured reports whether a running plugin serves the provider now.
func (p *pluginProvider) Configured() bool { return p.m.providerConn(p.id) != nil }

// streamItem is a part, or the end of the stream (end set, err maybe).
type streamItem struct {
	part provider.Part
	end  bool
	err  error
}

type stream struct {
	ch   chan streamItem
	done chan struct{}
}

func (m *Manager) providerConn(id string) *conn {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.procs {
		if p.conn != nil && contains(p.providers, id) {
			return p.conn
		}
	}
	return nil
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func newRequestID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "req_" + hex.EncodeToString(b[:])
}

// onPart routes a model/part notification to its stream. It blocks while
// the stream's buffer is full, and drops parts of a stream that ended.
func (m *Manager) onPart(params json.RawMessage) {
	var mp ModelPart
	if json.Unmarshal(params, &mp) != nil {
		return
	}
	m.smu.Lock()
	st, ok := m.streams[mp.RequestID]
	m.smu.Unlock()
	if !ok {
		return
	}
	part, ok := toPart(mp)
	if !ok {
		return
	}
	select {
	case st.ch <- streamItem{part: part}:
	case <-st.done:
	}
}

func toPart(mp ModelPart) (provider.Part, bool) {
	switch mp.Type {
	case "text":
		return provider.TextDelta{Text: mp.Text}, true
	case "reasoning":
		return provider.ReasoningDelta{Text: mp.Text}, true
	case "tool_call":
		args := []byte(mp.Arguments)
		if len(args) == 0 {
			args = []byte("{}")
		}
		return provider.ToolCall{ID: mp.ID, Name: mp.Name, Arguments: args}, true
	case "usage":
		return provider.Usage{InputTokens: mp.InputTokens, OutputTokens: mp.OutputTokens}, true
	case "finish":
		reason := provider.FinishReason(mp.Reason)
		switch reason {
		case provider.FinishStop, provider.FinishToolCalls, provider.FinishLength:
		default:
			reason = provider.FinishStop
		}
		return provider.Finish{Reason: reason, InputTokens: mp.InputTokens, OutputTokens: mp.OutputTokens}, true
	}
	return nil, false
}

func toModelRequest(id, providerID string, req provider.Request) ModelRequest {
	out := ModelRequest{RequestID: id, Provider: providerID, Model: req.Model, System: req.System,
		ToolChoice: string(req.ToolChoice), MaxOutput: req.MaxOut, Messages: []ModelMessage{}}
	for _, m := range req.Messages {
		mm := ModelMessage{Role: string(m.Role), Text: m.Text, ToolCallID: m.ToolCallID, IsError: m.IsError}
		for _, c := range m.ToolCalls {
			args := json.RawMessage(c.Arguments)
			if len(args) == 0 {
				args = json.RawMessage("{}")
			}
			mm.ToolCalls = append(mm.ToolCalls, ModelToolCall{ID: c.ID, Name: c.Name, Arguments: args})
		}
		out.Messages = append(out.Messages, mm)
	}
	for _, t := range req.Tools {
		spec := ToolSpec{Name: t.Name, Description: t.Description}
		if b, err := json.Marshal(t.Schema); err == nil {
			_ = json.Unmarshal(b, &spec.InputSchema)
		}
		out.Tools = append(out.Tools, spec)
	}
	return out
}

// providerError turns a plugin's error answer into a provider error. The
// error's data may carry {"kind": "rate_limit"} and the other kinds of
// provider.ErrKind; the default is a retryable server error.
func providerError(providerID, model string, err error) error {
	var re *RPCError
	if errors.As(err, &re) {
		kind := provider.KindServer
		var d struct {
			Kind string `json:"kind"`
		}
		if len(re.Data) > 0 && json.Unmarshal(re.Data, &d) == nil && d.Kind != "" {
			kind = provider.ErrKind(d.Kind)
		}
		return provider.NewError(providerID, model, 0, kind, re.Message)
	}
	if errors.Is(err, ErrClosed) {
		return provider.NewError(providerID, model, 0, provider.KindDropped, "the plugin serving "+providerID+" stopped")
	}
	return err
}

// Stream sends the request to the plugin and yields the parts it sends
// back. A stream without a finish part ends with stop, or tool_calls when
// it called tools.
func (p *pluginProvider) Stream(ctx context.Context, req provider.Request) iter.Seq2[provider.Part, error] {
	return func(yield func(provider.Part, error) bool) {
		c := p.m.providerConn(p.id)
		if c == nil {
			yield(nil, provider.NewError(p.id, req.Model, 0, provider.KindServer, "no running plugin serves "+p.id))
			return
		}
		id := newRequestID()
		st := &stream{ch: make(chan streamItem, streamBuffer), done: make(chan struct{})}
		p.m.smu.Lock()
		p.m.streams[id] = st
		p.m.smu.Unlock()
		ctx, cancel := context.WithCancel(ctx)
		var once sync.Once
		finish := func() {
			once.Do(func() {
				cancel()
				close(st.done)
				p.m.smu.Lock()
				delete(p.m.streams, id)
				p.m.smu.Unlock()
			})
		}
		defer finish()
		go func() {
			err := c.Call(ctx, "model/stream", toModelRequest(id, p.id, req), nil)
			select {
			case st.ch <- streamItem{end: true, err: err}:
			case <-st.done:
			}
		}()
		finished, calls := false, false
		for {
			select {
			case <-ctx.Done():
				yield(nil, ctx.Err())
				return
			case it := <-st.ch:
				if it.end {
					if it.err != nil {
						yield(nil, providerError(p.id, req.Model, it.err))
						return
					}
					if !finished {
						reason := provider.FinishStop
						if calls {
							reason = provider.FinishToolCalls
						}
						yield(provider.Finish{Reason: reason}, nil)
					}
					return
				}
				switch it.part.(type) {
				case provider.Finish:
					if finished {
						continue
					}
					finished = true
				case provider.ToolCall:
					calls = true
				}
				if !yield(it.part, nil) {
					return
				}
			}
		}
	}
}
