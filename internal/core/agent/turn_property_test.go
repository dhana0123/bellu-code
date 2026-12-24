package agent_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// Scripted provider behaviour -------------------------------------------

type tomToolKind int

const (
	tomToolOK       tomToolKind = iota // known, enabled, succeeds
	tomToolFails                       // known, enabled, returns an error (invalid arguments)
	tomToolUnknown                     // not on offer
	tomToolDisabled                    // on offer, disabled for the agent
)

type tomItem struct {
	typ  string // "text", "reasoning" or "tool"
	text string
	id   string
	tool tomToolKind
}

type tomEnd int

const (
	tomEndNormal   tomEnd = iota // Finish with a normal reason
	tomEndErr                    // stream error
	tomEndNoFinish               // stream ends without a Finish part
	tomEndFinishEr               // Finish with reason error
)

type tomAttempt struct {
	items []tomItem
	end   tomEnd
	kind  provider.ErrKind // for tomEndErr
}

func (a tomAttempt) calls() []tomItem {
	var out []tomItem
	for _, it := range a.items {
		if it.typ == "tool" {
			out = append(out, it)
		}
	}
	return out
}

func (it tomItem) name() string {
	switch it.tool {
	case tomToolUnknown:
		return "nope"
	case tomToolDisabled:
		return "write"
	}
	return "read"
}

func (it tomItem) args() []byte {
	if it.tool == tomToolFails {
		return []byte(`{"bad":true}`)
	}
	return []byte(`{}`)
}

// failure kind of an attempt, "" for a normal end.
func (a tomAttempt) failKind() provider.ErrKind {
	switch a.end {
	case tomEndErr:
		return a.kind
	case tomEndNoFinish:
		return provider.KindDropped
	case tomEndFinishEr:
		return provider.KindServer
	}
	return ""
}

var tomKinds = []provider.ErrKind{
	provider.KindRateLimit, provider.KindTimeout, provider.KindServer, provider.KindDropped,
	provider.KindAuth, provider.KindInvalidRequest, provider.KindUnknownModel,
}

func tomDrawAttempt(rt *rapid.T, label string, ids *int) tomAttempt {
	var a tomAttempt
	n := rapid.IntRange(0, 5).Draw(rt, label+"_items")
	for i := 0; i < n; i++ {
		switch rapid.IntRange(0, 3).Draw(rt, label+"_item_kind") {
		case 0:
			a.items = append(a.items, tomItem{typ: "text", text: rapid.StringMatching(`[a-z ]{1,6}`).Draw(rt, "text")})
		case 1:
			a.items = append(a.items, tomItem{typ: "reasoning", text: rapid.StringMatching(`[a-z ]{1,6}`).Draw(rt, "reasoning")})
		default:
			*ids++
			a.items = append(a.items, tomItem{
				typ: "tool", id: fmt.Sprintf("c%d", *ids),
				tool: tomToolKind(rapid.IntRange(0, 3).Draw(rt, "tool_kind")),
			})
		}
	}
	a.end = tomEnd(rapid.IntRange(0, 3).Draw(rt, label+"_end"))
	// Weight towards normal ends so that tool loops get deep.
	if a.end != tomEndNormal && rapid.IntRange(0, 2).Draw(rt, label+"_keep_failure") == 0 {
		a.end = tomEndNormal
	}
	if a.end == tomEndNormal {
		// A normal stop without visible output is an Empty_Response, which
		// the turn continues; the model here covers visible answers only.
		visible := false
		for _, it := range a.items {
			visible = visible || it.typ == "tool" || (it.typ == "text" && strings.TrimSpace(it.text) != "")
		}
		if !visible {
			a.items = append(a.items, tomItem{typ: "text", text: "ok"})
		}
	}
	if a.end == tomEndErr {
		a.kind = rapid.SampledFrom(tomKinds).Draw(rt, label+"_err_kind")
	}
	return a
}

func (a tomAttempt) turn() fake.Turn {
	var parts []provider.Part
	for _, it := range a.items {
		switch it.typ {
		case "text":
			parts = append(parts, provider.TextDelta{Text: it.text})
		case "reasoning":
			parts = append(parts, provider.ReasoningDelta{Text: it.text})
		default:
			parts = append(parts, provider.ToolCall{ID: it.id, Name: it.name(), Arguments: it.args()})
		}
	}
	switch a.end {
	case tomEndNormal:
		reason := provider.FinishStop
		if len(a.calls()) > 0 {
			reason = provider.FinishToolCalls
		}
		parts = append(parts, provider.Finish{Reason: reason})
		return fake.Turn{Parts: parts}
	case tomEndErr:
		return fake.Turn{Parts: parts, Err: &provider.Error{Kind: a.kind, Retryable: a.kind.Retryable(), Message: "scripted"}}
	case tomEndFinishEr:
		parts = append(parts, provider.Finish{Reason: provider.FinishError})
	}
	return fake.Turn{Parts: parts}
}

// dropFinish wraps the fake provider and removes every Finish part from the
// attempts listed in noFinish, so that the stream ends without a finish signal.
type tomProvider struct {
	inner    *fake.Provider
	noFinish map[int]bool
	mu       sync.Mutex
	n        int
}

func (p *tomProvider) ID() string             { return fake.ID }
func (p *tomProvider) NeedsCredentials() bool { return false }
func (p *tomProvider) Stream(ctx context.Context, req provider.Request) iter.Seq2[provider.Part, error] {
	p.mu.Lock()
	idx := p.n
	p.n++
	p.mu.Unlock()
	seq := p.inner.Stream(ctx, req)
	if !p.noFinish[idx] {
		return seq
	}
	return func(yield func(provider.Part, error) bool) {
		for part, err := range seq {
			if _, ok := part.(provider.Finish); ok {
				continue
			}
			if !yield(part, err) {
				return
			}
		}
	}
}

type tomTools struct{}

func (tomTools) Specs() []provider.ToolSpec {
	return []provider.ToolSpec{{Name: "read"}, {Name: "write"}}
}
func (tomTools) Run(_ context.Context, c provider.ToolCall, _ func(map[string]any)) (agent.ToolOutput, error) {
	if string(c.Arguments) == `{"bad":true}` {
		return agent.ToolOutput{}, errors.New("invalid arguments")
	}
	return agent.ToolOutput{Text: "ok:" + c.ID}, nil
}

type tomClock struct {
	mu     sync.Mutex
	delays []time.Duration
}

func (c *tomClock) Sleep(_ context.Context, d time.Duration) error {
	c.mu.Lock()
	c.delays = append(c.delays, d)
	c.mu.Unlock()
	return nil
}

// The model --------------------------------------------------------------

type tomExpPart struct {
	typ    string // session part type
	text   string
	call   tomItem
	status string // tool parts
	events int    // exact event count, 0 = at least one
	reason string // finish parts
}

type tomExpAttempt struct {
	// continued: a retried attempt that produced output; a synthetic
	// continue message follows it.
	continued bool
	parts     []tomExpPart
	outcome   string
	kind      provider.ErrKind // typed error stored on the message, "" for none
	reason    string
	calls     []tomItem
}

type tomExpTurn struct {
	attempts []tomExpAttempt
	outcome  string
	errKind  provider.ErrKind
	retries  int
}

func tomToolStatus(k tomToolKind) (status string, events int) {
	switch k {
	case tomToolOK:
		return "completed", 3 // pending, running, completed
	case tomToolFails:
		return "error", 3 // pending, running, error
	}
	return "error", 2 // pending, error (never started)
}

// tomModel computes what a turn must record for a script.
func tomModel(script []tomAttempt, maxRetries int) tomExpTurn {
	var m tomExpTurn
	retries, timeouts := 0, 0
	for _, a := range script {
		ea := tomExpAttempt{outcome: session.OutcomeCompleted, calls: a.calls()}
		failed := a.failKind() != ""
		for _, it := range a.items {
			last := len(ea.parts) - 1
			switch it.typ {
			case "text", "reasoning":
				typ := session.PartText
				if it.typ == "reasoning" {
					typ = session.PartReasoning
				}
				if last >= 0 && ea.parts[last].typ == typ {
					ea.parts[last].text += it.text
				} else {
					ea.parts = append(ea.parts, tomExpPart{typ: typ, text: it.text})
				}
			default:
				p := tomExpPart{typ: session.PartTool, call: it}
				if failed {
					// Calls start while the stream runs, so a call of a failed
					// attempt may have finished, run or never started when the
					// stream failed: any terminal status, any event count.
					p.status, p.events = "", 0
				} else {
					p.status, p.events = tomToolStatus(it.tool)
				}
				ea.parts = append(ea.parts, p)
			}
		}
		if failed {
			ea.outcome = session.OutcomeFailed
			ea.kind = a.failKind()
			timeoutOK := ea.kind != provider.KindTimeout || timeouts < agent.MaxTimeoutRetries
			if ea.kind.Retryable() && retries < maxRetries && timeoutOK {
				ea.kind = "" // stored only when retries are used up
				ea.continued = len(a.items) > 0
				if a.kind == provider.KindTimeout && a.end == tomEndErr {
					timeouts++
				}
				retries++
				m.retries++
				m.attempts = append(m.attempts, ea)
				continue
			}
			m.attempts = append(m.attempts, ea)
			m.outcome, m.errKind = session.OutcomeFailed, a.failKind()
			return m
		}
		timeouts = 0
		ea.reason = string(provider.FinishStop)
		if len(ea.calls) > 0 {
			ea.reason = string(provider.FinishToolCalls)
		}
		ea.parts = append(ea.parts, tomExpPart{typ: session.PartFinish, events: 1, reason: ea.reason})
		m.attempts = append(m.attempts, ea)
		retries = 0
		if len(ea.calls) == 0 {
			m.outcome = session.OutcomeCompleted
			return m
		}
	}
	panic("script ended before the turn did")
}

// Property ---------------------------------------------------------------

func tomJSONEqual(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return bytes.Equal(a, b)
	}
	return reflect.DeepEqual(x, y)
}

// Feature: bellu-code-clean-rebuild, Property 19: Turn outcome model
//
// **Validates: Requirements 7.5, 9.2, 9.3, 9.4, 9.8, 9.9, 10.9**
func TestProperty19TurnOutcomeModel(t *testing.T) {
	dir := t.TempDir()
	iter := 0
	rapid.Check(t, func(rt *rapid.T) {
		iter++
		ids := 0
		n := rapid.IntRange(1, 5).Draw(rt, "attempts")
		script := make([]tomAttempt, 0, n+1)
		for i := 0; i < n; i++ {
			script = append(script, tomDrawAttempt(rt, fmt.Sprintf("a%d", i), &ids))
		}
		// A final plain completion guarantees that the script ends the turn.
		script = append(script, tomAttempt{items: []tomItem{{typ: "text", text: "end"}}})
		maxRetries := rapid.IntRange(0, 4).Draw(rt, "max_retries")
		want := tomModel(script, maxRetries)

		turns := make([]fake.Turn, len(script))
		noFinish := map[int]bool{}
		for i, a := range script {
			turns[i] = a.turn()
			if a.end == tomEndNoFinish {
				noFinish[i] = true
			}
		}
		fp := fake.New(turns...)
		prov := &tomProvider{inner: fp, noFinish: noFinish}

		ctx := context.Background()
		db, err := session.Open(ctx, filepath.Join(dir, fmt.Sprintf("p19-%d.db", iter)))
		if err != nil {
			rt.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec(`INSERT INTO project (id, root, name, time_created) VALUES ('prj_1','/a','a',1)`); err != nil {
			rt.Fatal(err)
		}
		bus := event.New()
		st := session.NewStore(db, bus)
		s, err := st.CreateSession(ctx, session.CreateSession{ProjectID: "prj_1"})
		if err != nil {
			rt.Fatal(err)
		}
		clk := &tomClock{}
		r := agent.NewRunner(agent.Deps{
			Store: st, Bus: bus, SessionID: s.ID, Provider: prov, Tools: tomTools{},
			MaxRetries: &maxRetries, Clock: clk,
		})
		if _, err := r.Start(ctx, agent.PromptInput{
			Text: "hi", Model: "fake/m",
			Agent: agent.Agent{Name: "build", Tools: map[string]bool{"write": false}},
		}); err != nil {
			rt.Fatal(err)
		}
		wctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		if err := r.Wait(wctx); err != nil {
			rt.Fatal(err)
		}

		// Messages: the user message, then one assistant message per attempt.
		msgs, err := st.Messages(ctx, s.ID)
		if err != nil {
			rt.Fatal(err)
		}
		// A retried attempt that produced output is followed by one synthetic
		// continue message.
		continues := 0
		for _, ea := range want.attempts {
			if ea.continued {
				continues++
			}
		}
		if len(msgs) != 1+len(want.attempts)+continues {
			rt.Fatalf("messages = %d, want %d", len(msgs), 1+len(want.attempts)+continues)
		}
		if msgs[0].Message.Role != session.RoleUser || len(msgs[0].Parts) != 1 {
			rt.Fatalf("user message = %+v", msgs[0])
		}
		var attemptMsgs []session.MessageWithParts
		for i := 1; i < len(msgs); i++ {
			if msgs[i].Message.Role == session.RoleUser {
				if !msgs[i].Message.Synthetic || !want.attempts[len(attemptMsgs)-1].continued {
					rt.Fatalf("unexpected user message after attempt %d", len(attemptMsgs)-1)
				}
				continue
			}
			attemptMsgs = append(attemptMsgs, msgs[i])
		}
		var storedOrder []string
		for i, ea := range want.attempts {
			got := attemptMsgs[i]
			if got.Message.Role != session.RoleAssistant || got.Message.Outcome != ea.outcome {
				rt.Fatalf("attempt %d: role=%s outcome=%q, want %q", i, got.Message.Role, got.Message.Outcome, ea.outcome)
			}
			if ea.outcome == session.OutcomeCompleted && got.Message.FinishReason != ea.reason {
				rt.Fatalf("attempt %d: finish reason %q, want %q", i, got.Message.FinishReason, ea.reason)
			}
			if ea.kind == "" {
				if len(got.Message.Error) != 0 {
					rt.Fatalf("attempt %d: unexpected error %s", i, got.Message.Error)
				}
			} else {
				var pe provider.Error
				if err := json.Unmarshal(got.Message.Error, &pe); err != nil || pe.Kind != ea.kind {
					rt.Fatalf("attempt %d: stored error %s, want kind %s", i, got.Message.Error, ea.kind)
				}
			}
			if len(got.Parts) != len(ea.parts) {
				rt.Fatalf("attempt %d: %d parts, want %d: %+v", i, len(got.Parts), len(ea.parts), got.Parts)
			}
			for j, ep := range ea.parts {
				gp := got.Parts[j]
				storedOrder = append(storedOrder, gp.ID)
				if gp.Type != ep.typ {
					rt.Fatalf("attempt %d part %d: type %s, want %s", i, j, gp.Type, ep.typ)
				}
				var d struct {
					Text   string `json:"text"`
					Reason string `json:"reason"`
					Tool   string `json:"tool"`
					Status string `json:"status"`
					Output string `json:"output"`
					Error  string `json:"error"`
				}
				if err := json.Unmarshal(gp.Data, &d); err != nil {
					rt.Fatal(err)
				}
				switch ep.typ {
				case session.PartText, session.PartReasoning:
					if d.Text != ep.text {
						rt.Fatalf("attempt %d part %d: text %q, want %q", i, j, d.Text, ep.text)
					}
				case session.PartFinish:
					if d.Reason != ep.reason {
						rt.Fatalf("attempt %d part %d: reason %q, want %q", i, j, d.Reason, ep.reason)
					}
				case session.PartTool:
					terminal := d.Status == "completed" || d.Status == "error"
					if gp.CallID != ep.call.id || d.Tool != ep.call.name() || (ep.status != "" && d.Status != ep.status) || !terminal {
						rt.Fatalf("attempt %d part %d: tool part %+v, want call %s %s %s", i, j, d, ep.call.id, ep.call.name(), ep.status)
					}
					if ep.status == "completed" && (d.Output != "ok:"+ep.call.id || d.Error != "") {
						rt.Fatalf("attempt %d part %d: result %+v", i, j, d)
					}
					if ep.status == "error" && d.Error == "" {
						rt.Fatalf("attempt %d part %d: error result without text", i, j)
					}
				}
			}
		}

		// Requests: one per attempt; every call of a step has a linked result
		// in the next request.
		reqs := fp.Requests()
		if len(reqs) != len(want.attempts) {
			rt.Fatalf("requests = %d, want %d", len(reqs), len(want.attempts))
		}
		for i, ea := range want.attempts {
			if ea.outcome != session.OutcomeCompleted || len(ea.calls) == 0 {
				continue
			}
			results := map[string]provider.Message{}
			for _, m := range reqs[i+1].Messages {
				if m.Role == provider.RoleToolResult {
					results[m.ToolCallID] = m
				}
			}
			for _, c := range ea.calls {
				m, ok := results[c.id]
				if !ok {
					rt.Fatalf("attempt %d: no result for call %s in the next request", i, c.id)
				}
				if c.tool == tomToolOK && (m.IsError || m.Text != "ok:"+c.id) {
					rt.Fatalf("call %s result = %+v", c.id, m)
				}
				if c.tool != tomToolOK && (!m.IsError || m.Text == "") {
					rt.Fatalf("call %s should have an error result, got %+v", c.id, m)
				}
			}
		}

		// Retries waited out the schedule.
		if len(clk.delays) != want.retries {
			rt.Fatalf("retry waits = %d, want %d", len(clk.delays), want.retries)
		}

		// Events.
		partEvents := map[string][]json.RawMessage{}
		var firstSeen []string
		idle, errs := 0, 0
		idleAt, errAt := -1, -1
		evs := bus.Snapshot()
		for i, e := range evs {
			switch e.Type {
			case event.TypeMessagePartUpdate:
				var p struct {
					Part session.Part `json:"part"`
				}
				if err := json.Unmarshal(e.Data, &p); err != nil {
					rt.Fatal(err)
				}
				if _, seen := partEvents[p.Part.ID]; !seen {
					firstSeen = append(firstSeen, p.Part.ID)
				}
				partEvents[p.Part.ID] = append(partEvents[p.Part.ID], p.Part.Data)
			case event.TypeSessionIdle:
				idle++
				idleAt = i
				var p struct {
					Outcome string `json:"outcome"`
				}
				_ = json.Unmarshal(e.Data, &p)
				if p.Outcome != want.outcome {
					rt.Fatalf("idle outcome %q, want %q", p.Outcome, want.outcome)
				}
			case event.TypeSessionError:
				errs++
				errAt = i
				var p struct {
					Error provider.Error `json:"error"`
				}
				if err := json.Unmarshal(e.Data, &p); err != nil || p.Error.Kind != want.errKind {
					rt.Fatalf("session.error %s, want kind %s", e.Data, want.errKind)
				}
			}
		}
		if idle != 1 || idleAt != len(evs)-1 {
			rt.Fatalf("idle events = %d (last at %d of %d)", idle, idleAt, len(evs))
		}
		wantErrs := 0
		if want.outcome == session.OutcomeFailed {
			wantErrs = 1
		}
		if errs != wantErrs || (errs == 1 && errAt > idleAt) {
			rt.Fatalf("session.error events = %d, want %d", errs, wantErrs)
		}
		// Parts appear in the event stream in stored order, once per change,
		// ending in the stored state.
		var wantFirst []string
		wantFirst = append(wantFirst, msgs[0].Parts[0].ID)
		k := 0
		for _, m := range msgs[1:] {
			if m.Message.Synthetic {
				wantFirst = append(wantFirst, m.Parts[0].ID)
				continue
			}
			wantFirst = append(wantFirst, storedOrder[k:k+len(m.Parts)]...)
			k += len(m.Parts)
		}
		if !reflect.DeepEqual(firstSeen, wantFirst) {
			rt.Fatalf("part event order %v, want %v", firstSeen, wantFirst)
		}
		check := func(id string, wantN int, stored json.RawMessage) {
			datas := partEvents[id]
			if len(datas) == 0 || (wantN > 0 && len(datas) != wantN) {
				rt.Fatalf("part %s: %d events, want %d", id, len(datas), wantN)
			}
			if !tomJSONEqual(datas[len(datas)-1], stored) {
				rt.Fatalf("part %s: last event %s differs from stored %s", id, datas[len(datas)-1], stored)
			}
			for k := 1; k < len(datas); k++ {
				if tomJSONEqual(datas[k-1], datas[k]) {
					rt.Fatalf("part %s: event %d repeats the previous state", id, k)
				}
			}
		}
		check(msgs[0].Parts[0].ID, 1, msgs[0].Parts[0].Data)
		for i, ea := range want.attempts {
			for j, ep := range ea.parts {
				gp := attemptMsgs[i].Parts[j]
				check(gp.ID, ep.events, gp.Data)
			}
		}
	})
}
