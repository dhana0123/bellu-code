package store

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
	"pgregory.net/rapid"
)

const ruSession = "s"

func ruMsgID(i int) string  { return fmt.Sprintf("m%d", i) }
func ruPartID(i int) string { return fmt.Sprintf("p%d", i) }

func ruText(t *rapid.T, label string) string {
	return rapid.StringN(0, 12, -1).Draw(t, label)
}

// ruLoaded generates a session loaded with messages and parts.
func ruLoaded(t *rapid.T) (State, int, []int) {
	nm := rapid.IntRange(1, 5).Draw(t, "messages")
	counts := make([]int, nm)
	var loaded []wire.MessageWithParts
	for i := 0; i < nm; i++ {
		counts[i] = rapid.IntRange(0, 4).Draw(t, "parts")
		mp := wire.MessageWithParts{Message: wire.Message{ID: ruMsgID(i), SessionID: ruSession, Seq: int64(i + 1), Role: "assistant"}}
		for j := 0; j < counts[i]; j++ {
			d, _ := json.Marshal(map[string]string{"text": ruText(t, "text")})
			typ := rapid.SampledFrom([]string{wire.PartText, wire.PartReasoning}).Draw(t, "type")
			mp.Parts = append(mp.Parts, wire.Part{ID: fmt.Sprintf("%s-%s", ruMsgID(i), ruPartID(j)), MessageID: ruMsgID(i),
				SessionID: ruSession, Ordinal: j, Type: typ, Data: d})
		}
		loaded = append(loaded, mp)
	}
	s := NewState()
	s.Route = Route{Kind: RouteSession, SessionID: ruSession}
	s, _ = Reduce(s, MessagesLoaded{SessionID: ruSession, Messages: loaded})
	return s, nm, counts
}

func ruSnap(t *rapid.T, m *MessageState) string {
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func ruPartSnap(t *rapid.T, p PartState) string {
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Feature: bellu-code-tui, Property 9: A part update changes only its own row
// **Validates: Requirements 4.1**
func TestPropRowUpdateChangesOnlyOwnRow(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		s, nm, counts := ruLoaded(t)
		target := rapid.IntRange(0, nm-1).Draw(t, "target")
		tid := ruMsgID(target)
		var msg Msg
		var targetPart string // part id changed, "" when only the message changes
		switch rapid.IntRange(0, 3).Draw(t, "event") {
		case 0: // message.updated for an existing message (same seq)
			old := s.Sessions[ruSession].Messages[tid].Meta
			old.Agent = ruText(t, "agent")
			msg = MessageUpdated{Data: wire.MessageUpdatedData{Message: old}}
		case 1: // full part: overwrite existing or add a new one
			j := rapid.IntRange(0, counts[target]).Draw(t, "part")
			targetPart = fmt.Sprintf("%s-%s", tid, ruPartID(j))
			d, _ := json.Marshal(map[string]string{"text": ruText(t, "text")})
			msg = PartUpdated{Data: wire.PartUpdatedData{Part: wire.Part{ID: targetPart, MessageID: tid,
				SessionID: ruSession, Ordinal: j, Type: wire.PartText, Data: d}}}
		default: // text or reasoning delta on an existing or new part
			j := rapid.IntRange(0, counts[target]).Draw(t, "part")
			targetPart = fmt.Sprintf("%s-%s", tid, ruPartID(j))
			kind := rapid.SampledFrom([]DeltaKind{DeltaText, DeltaReasoning}).Draw(t, "kind")
			msg = PartDelta{Kind: kind, Data: wire.PartDeltaData{SessionID: ruSession, MessageID: tid,
				PartID: targetPart, Delta: ruText(t, "delta")}}
		}

		before := s.Sessions[ruSession]
		msgBefore := map[string]string{}
		partBefore := map[string]string{}
		for id, m := range before.Messages {
			msgBefore[id] = ruSnap(t, m)
			for _, p := range m.Parts {
				partBefore[id+"/"+p.Part.ID] = ruPartSnap(t, p)
			}
		}
		orderBefore := fmt.Sprint(before.Order)

		s2, _ := Reduce(s, msg)
		after := s2.Sessions[ruSession]

		if len(after.Messages) != len(before.Messages) {
			t.Fatalf("message count changed: %d -> %d", len(before.Messages), len(after.Messages))
		}
		if fmt.Sprint(after.Order) != orderBefore {
			t.Fatalf("order changed: %s -> %v", orderBefore, after.Order)
		}
		for id, m := range after.Messages {
			if id != tid {
				if got := ruSnap(t, m); got != msgBefore[id] {
					t.Fatalf("untargeted message %s changed:\n%s\n%s", id, msgBefore[id], got)
				}
				continue
			}
			if m.Version <= before.Messages[id].Version {
				t.Fatalf("target message version not bumped")
			}
			for _, p := range m.Parts {
				if p.Part.ID == targetPart {
					continue
				}
				if got := ruPartSnap(t, p); got != partBefore[id+"/"+p.Part.ID] {
					t.Fatalf("untargeted part %s changed", p.Part.ID)
				}
			}
			for k := range partBefore {
				found := false
				for _, p := range m.Parts {
					if k == id+"/"+p.Part.ID {
						found = true
					}
				}
				if !found && k[:len(id)+1] == id+"/" {
					t.Fatalf("part %s disappeared", k)
				}
			}
		}
		// The targeted part, when present, has a bumped version.
		if targetPart != "" {
			var nv int
			for _, p := range after.Messages[tid].Parts {
				if p.Part.ID == targetPart {
					nv = p.Version
				}
			}
			ov := 0
			for _, p := range before.Messages[tid].Parts {
				if p.Part.ID == targetPart {
					ov = p.Version
				}
			}
			if nv <= ov {
				t.Fatalf("target part version %d -> %d", ov, nv)
			}
		}
	})
}
