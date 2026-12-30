package store_test

import (
	"encoding/json"
	"fmt"
	"sort"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

const rsSession = "s1"

// rsCore is a fake Core session: the authoritative message list.
type rsCore struct {
	seq      int64
	nextPart int
	msgs     map[string]*wire.Message
	parts    map[string][]wire.Part // by message id, in ordinal order
	ids      []string               // message ids ever created, creation order
}

func rsNewCore() *rsCore {
	return &rsCore{msgs: map[string]*wire.Message{}, parts: map[string][]wire.Part{}}
}

func rsData(kv map[string]any) json.RawMessage {
	b, _ := json.Marshal(kv)
	return b
}

// rsFinal returns the Core's message list as GET /message would: by seq.
func (c *rsCore) final() []wire.MessageWithParts {
	var out []wire.MessageWithParts
	for _, m := range c.msgs {
		out = append(out, wire.MessageWithParts{Message: *m, Parts: append([]wire.Part(nil), c.parts[m.ID]...)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Message.Seq < out[j].Message.Seq })
	return out
}

// rsEvent draws one event the Core can emit given its current state.
func rsEvent(t *rapid.T, c *rsCore, i int) store.Msg {
	live := make([]string, 0, len(c.msgs))
	for _, id := range c.ids {
		if c.msgs[id] != nil {
			live = append(live, id)
		}
	}
	var textParts [][2]string // message id, part id
	for _, id := range live {
		for _, p := range c.parts[id] {
			if p.Type == wire.PartText || p.Type == wire.PartReasoning {
				textParts = append(textParts, [2]string{id, p.ID})
			}
		}
	}
	kinds := []string{"newmsg"}
	if len(live) > 0 {
		kinds = append(kinds, "newmsg", "upd", "part", "part", "remove")
	}
	if len(textParts) > 0 {
		kinds = append(kinds, "delta", "delta", "fullpart")
	}
	switch rapid.SampledFrom(kinds).Draw(t, "kind") {
	case "upd":
		id := rapid.SampledFrom(live).Draw(t, "msg")
		m := *c.msgs[id]
		m.FinishReason = rapid.SampledFrom([]string{"", "stop", "tool_calls"}).Draw(t, "finish")
		c.msgs[id] = &m
		return store.MessageUpdated{Data: wire.MessageUpdatedData{Message: m}}
	case "remove":
		id := rapid.SampledFrom(live).Draw(t, "msg")
		delete(c.msgs, id)
		delete(c.parts, id)
		return store.MessageRemoved{Data: wire.MessageRemovedData{SessionID: rsSession, MessageID: id}}
	case "part":
		id := rapid.SampledFrom(live).Draw(t, "msg")
		c.nextPart++
		p := wire.Part{ID: fmt.Sprintf("p%d", c.nextPart), MessageID: id, SessionID: rsSession, Ordinal: len(c.parts[id])}
		switch rapid.IntRange(0, 3).Draw(t, "ptype") {
		case 0:
			p.Type = wire.PartText
			p.Data = rsData(map[string]any{"text": rapid.StringN(0, 12, -1).Draw(t, "text")})
		case 1:
			p.Type = wire.PartReasoning
			p.Data = rsData(map[string]any{"text": rapid.StringN(0, 12, -1).Draw(t, "rtext")})
		case 2:
			p.Type = wire.PartTool
			p.CallID = fmt.Sprintf("c%d", c.nextPart)
			p.Data = rsData(map[string]any{
				"tool":   rapid.SampledFrom([]string{"read", "grep", "bash", "edit"}).Draw(t, "tool"),
				"status": rapid.SampledFrom([]string{"pending", "running", "completed", "error"}).Draw(t, "status"),
			})
		default:
			p.Type = "finish"
			p.Data = rsData(map[string]any{"reason": "stop"})
		}
		c.parts[id] = append(c.parts[id], p)
		return store.PartUpdated{Data: wire.PartUpdatedData{Part: p}}
	case "fullpart":
		tp := rapid.SampledFrom(textParts).Draw(t, "tp")
		ps := c.parts[tp[0]]
		for k := range ps {
			if ps[k].ID == tp[1] {
				ps[k] = ps[k].WithText(rapid.StringN(0, 12, -1).Draw(t, "ftext"))
				return store.PartUpdated{Data: wire.PartUpdatedData{Part: ps[k]}}
			}
		}
		panic("unreachable")
	case "delta":
		tp := rapid.SampledFrom(textParts).Draw(t, "tp")
		d := rapid.StringN(1, 8, -1).Draw(t, "delta")
		ps := c.parts[tp[0]]
		kind := store.DeltaText
		for k := range ps {
			if ps[k].ID == tp[1] {
				if ps[k].Type == wire.PartReasoning {
					kind = store.DeltaReasoning
				}
				ps[k] = ps[k].WithText(ps[k].Text() + d)
			}
		}
		return store.PartDelta{Kind: kind, Data: wire.PartDeltaData{SessionID: rsSession, MessageID: tp[0], PartID: tp[1], Delta: d}}
	default: // newmsg
		c.seq++
		id := fmt.Sprintf("m%d", i)
		role := rapid.SampledFrom([]string{"user", "assistant", "assistant"}).Draw(t, "role")
		m := wire.Message{ID: id, SessionID: rsSession, Seq: c.seq, Role: role, TurnID: fmt.Sprintf("t%d", c.seq/3)}
		c.msgs[id] = &m
		c.ids = append(c.ids, id)
		return store.MessageUpdated{Data: wire.MessageUpdatedData{Message: m}}
	}
}

type rsRow struct {
	Kind string
	ID   string
	Text string
}

func rsTimeline(s store.State) []rsRow {
	ss := s.Sessions[rsSession]
	var msgs []*store.MessageState
	if ss != nil {
		for _, id := range ss.Order {
			msgs = append(msgs, ss.Messages[id])
		}
	}
	var out []rsRow
	for _, r := range timeline.BuildRows(msgs, timeline.RowOpts{Grouping: timeline.GroupAuto}) {
		out = append(out, rsRow{Kind: string(r.Kind), ID: r.ID, Text: r.Text})
	}
	return out
}

func rsOpen() store.State {
	s := store.NewState()
	s.Route = store.Route{Kind: store.RouteSession, SessionID: rsSession}
	return s
}

// Feature: bellu-code-tui, Property 14: Resync converges to a fresh load
//
// **Validates: Requirements 19.5, 4.12, 13.6**
func TestProperty14ResyncConverges(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		core := rsNewCore()
		n := rapid.IntRange(1, 200).Draw(t, "n")

		s := rsOpen()
		// Start from an initial load of the empty session, as opening it does.
		s, _ = store.Reduce(s, store.MessagesLoaded{SessionID: rsSession})
		for i := 0; i < n; i++ {
			s, _ = store.Reduce(s, rsEvent(t, core, i))
		}

		final := core.final()
		s, _ = store.Reduce(s, store.ServerResync{})
		s, _ = store.Reduce(s, store.MessagesLoaded{SessionID: rsSession, Messages: final})

		fresh, _ := store.Reduce(rsOpen(), store.MessagesLoaded{SessionID: rsSession, Messages: final})

		got, want := rsTimeline(s), rsTimeline(fresh)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("timeline after resync differs from fresh load\n got: %v\nwant: %v", got, want)
		}
		if ss := s.Sessions[rsSession]; ss == nil || ss.Loading != store.LoadLoaded {
			t.Fatalf("session not loaded after resync reload")
		}
	})
}
