package session

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// Feature: bellu-code-clean-rebuild, Property 13: Session storage round trip
//
// **Validates: Requirements 8.2, 8.3**
//
// For any session with any sequence of messages and parts (all part types,
// Unicode text, large tool output), writing it, closing and reopening the
// database, then reading it returns equal messages and parts, field by field,
// in the written order.
//
// Feature: reasoning-timeline-parity, Property 6: Reasoning data round trip in the store
//
// **Validates: Requirements 2.6, 5.6**
//
// The same test also draws random reasoning_effort and notice values for
// messages, and reasoning parts with arbitrary text, signature and redacted
// data (empty, long and non-ASCII strings included); all of them, Secret
// included, come back equal after a reopen. An update of a part with
// Secret == nil keeps the stored secret.

var rtPartTypes = []string{PartText, PartReasoning, PartTool, PartAttachment, PartCompaction, PartFinish, PartNotice}

// rtNotice draws an optional message notice.
func rtNotice(t *rapid.T) *Notice {
	if !rapid.Bool().Draw(t, "hasNotice") {
		return nil
	}
	return &Notice{
		Source:    rapid.SampledFrom([]string{"subagent", "shell", "", "源"}).Draw(t, "nsource"),
		State:     rapid.SampledFrom([]string{"", OutcomeCompleted, OutcomeAborted, OutcomeFailed}).Draw(t, "nstate"),
		SessionID: rapid.SampledFrom([]string{"", "ses_kid", "ses_é"}).Draw(t, "nsession"),
	}
}

// rtSecret draws an optional part secret. An all-empty secret is stored as
// none, so the expected value for it is nil.
func rtSecret(t *rapid.T) (drawn, want *PartSecret) {
	if !rapid.Bool().Draw(t, "hasSecret") {
		return nil, nil
	}
	sec := &PartSecret{Signature: rtText(t, "sig"), RedactedData: rtText(t, "redacted")}
	if *sec == (PartSecret{}) {
		return sec, nil
	}
	return sec, sec
}

// rtText draws Unicode text, occasionally very large (tool output).
func rtText(t *rapid.T, label string) string {
	s := rapid.String().Draw(t, label)
	if rapid.IntRange(0, 9).Draw(t, label+"Large") == 0 {
		unit := rapid.StringN(1, 64, -1).Draw(t, label+"Unit")
		s += strings.Repeat(unit, (200*1024)/len(unit)+1)
	}
	return s
}

func rtData(t *rapid.T, typ string) json.RawMessage {
	var v any
	switch typ {
	case PartTool:
		v = map[string]any{
			"name":   rapid.StringMatching(`[a-z_]{1,12}`).Draw(t, "tool"),
			"input":  map[string]any{"arg": rapid.String().Draw(t, "arg")},
			"output": rtText(t, "output"),
		}
	case PartCompaction:
		v = map[string]any{"through_message_id": rapid.StringMatching(`msg_[0-9a-z]{4,8}`).Draw(t, "through"), "summary": rtText(t, "summary")}
	case PartFinish:
		v = map[string]any{"reason": rapid.SampledFrom([]string{"stop", "length", "tool-calls"}).Draw(t, "reason")}
	case PartAttachment:
		v = map[string]any{"mime": "text/plain", "name": rapid.String().Draw(t, "fname"), "content": rtText(t, "content")}
	default:
		v = map[string]any{"text": rtText(t, "text")}
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func rtOptInt(t *rapid.T, label string) *int64 {
	if !rapid.Bool().Draw(t, label+"Set") {
		return nil
	}
	v := rapid.Int64Range(0, 1<<40).Draw(t, label)
	return &v
}

func TestPropertySessionStorageRoundTrip(t *testing.T) {
	ctx := context.Background()
	rapid.Check(t, func(rt *rapid.T) {
		dir, err := os.MkdirTemp("", "session-rt-")
		if err != nil {
			rt.Fatal(err)
		}
		defer os.RemoveAll(dir)
		path := filepath.Join(dir, "bellu.db")

		db, err := Open(ctx, path)
		if err != nil {
			rt.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO project (id, root, name, time_created) VALUES ('prj_rt','/rt','rt',1)`); err != nil {
			rt.Fatal(err)
		}
		st := NewStore(db, nil)
		ses, err := st.CreateSession(ctx, CreateSession{ProjectID: "prj_rt"})
		if err != nil {
			rt.Fatal(err)
		}

		var want []MessageWithParts
		nMsgs := rapid.IntRange(0, 6).Draw(rt, "messages")
		for i := 0; i < nMsgs; i++ {
			m := Message{
				ID:              NewMessageID(),
				SessionID:       ses.ID,
				Role:            rapid.SampledFrom([]string{RoleUser, RoleAssistant}).Draw(rt, "role"),
				TurnID:          rapid.SampledFrom([]string{"", "turn_1", "turn_é"}).Draw(rt, "turn"),
				Agent:           rapid.SampledFrom([]string{"", "build", "plan"}).Draw(rt, "agent"),
				ProviderID:      rapid.SampledFrom([]string{"", "anthropic", "openai"}).Draw(rt, "prov"),
				ModelID:         rapid.SampledFrom([]string{"", "m-1", "模型"}).Draw(rt, "model"),
				Outcome:         rapid.SampledFrom([]string{"", OutcomeCompleted, OutcomeAborted, OutcomeFailed}).Draw(rt, "outcome"),
				TokensInput:     rtOptInt(rt, "tin"),
				TokensOutput:    rtOptInt(rt, "tout"),
				FinishReason:    rapid.SampledFrom([]string{"", "stop", "length"}).Draw(rt, "finish"),
				TimeCreated:     rapid.Int64Range(1, 1<<41).Draw(rt, "created"),
				ReasoningEffort: rapid.SampledFrom([]string{"", "none", "low", "medium", "high", "max", "ünï"}).Draw(rt, "effort"),
				Notice:          rtNotice(rt),
			}
			if rapid.Bool().Draw(rt, "hasError") {
				b, _ := json.Marshal(map[string]any{"message": rapid.String().Draw(rt, "errmsg")})
				m.Error = b
			}
			m.TimeCompleted = rtOptInt(rt, "completed")
			if err := st.AppendMessage(ctx, m); err != nil {
				rt.Fatal(err)
			}
			m.Seq = int64(i + 1)

			mw := MessageWithParts{Message: m, Parts: []Part{}}
			nParts := rapid.IntRange(0, 5).Draw(rt, "parts")
			for j := 0; j < nParts; j++ {
				typ := rapid.SampledFrom(rtPartTypes).Draw(rt, "ptype")
				p := Part{
					ID:          NewPartID(),
					MessageID:   m.ID,
					Type:        typ,
					Data:        rtData(rt, typ),
					TimeCreated: rapid.Int64Range(1, 1<<41).Draw(rt, "pcreated"),
					TimeUpdated: rapid.Int64Range(1, 1<<41).Draw(rt, "pupdated"),
				}
				if typ == PartTool {
					p.CallID = rapid.StringMatching(`call_[0-9a-z]{1,10}`).Draw(rt, "call")
				}
				var wantSecret *PartSecret
				if typ == PartReasoning {
					p.Secret, wantSecret = rtSecret(rt)
				}
				if err := st.UpsertPart(ctx, p); err != nil {
					rt.Fatal(err)
				}
				if typ == PartReasoning && rapid.Bool().Draw(rt, "update") {
					// A later commit without a secret keeps the stored one.
					p.Secret = nil
					p.Data = rtData(rt, typ)
					p.TimeUpdated = rapid.Int64Range(1, 1<<41).Draw(rt, "pupdated2")
					if err := st.UpsertPart(ctx, p); err != nil {
						rt.Fatal(err)
					}
				}
				p.Secret = wantSecret
				p.SessionID, p.Ordinal = ses.ID, int64(j)
				mw.Parts = append(mw.Parts, p)
			}
			want = append(want, mw)
		}

		before, err := st.Messages(ctx, ses.ID)
		if err != nil {
			rt.Fatal(err)
		}
		if err := db.Close(); err != nil {
			rt.Fatal(err)
		}

		db2, err := Open(ctx, path)
		if err != nil {
			rt.Fatal(err)
		}
		defer db2.Close()
		got, err := NewStore(db2, nil).Messages(ctx, ses.ID)
		if err != nil {
			rt.Fatal(err)
		}

		if len(got) != len(want) {
			rt.Fatalf("message count: got %d want %d", len(got), len(want))
		}
		for i := range want {
			if !reflect.DeepEqual(got[i].Message, want[i].Message) {
				rt.Fatalf("message %d differs:\n got %+v\nwant %+v", i, got[i].Message, want[i].Message)
			}
			if len(got[i].Parts) != len(want[i].Parts) {
				rt.Fatalf("message %d part count: got %d want %d", i, len(got[i].Parts), len(want[i].Parts))
			}
			for j := range want[i].Parts {
				g, w := got[i].Parts[j], want[i].Parts[j]
				if !reflect.DeepEqual(g, w) {
					rt.Fatalf("message %d part %d differs: id %s/%s type %s/%s ordinal %d/%d data equal=%v secret equal=%v",
						i, j, g.ID, w.ID, g.Type, w.Type, g.Ordinal, w.Ordinal, string(g.Data) == string(w.Data),
						reflect.DeepEqual(g.Secret, w.Secret))
				}
			}
		}
		if !reflect.DeepEqual(before, got) {
			rt.Fatalf("read before close differs from read after reopen")
		}
	})
}
