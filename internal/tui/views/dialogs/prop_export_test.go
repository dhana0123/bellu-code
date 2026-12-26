package dialogs

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// propExportData is a generated export whose texts carry unique markers.
type propExportData struct {
	data    ExportData
	times   []int64  // every time the markdown can show
	texts   []string // markers that always show
	think   []string // reasoning markers
	details []string // tool input and output markers
}

func drawPropExport(rt *rapid.T) propExportData {
	var f propExportData
	next := int64(1_700_000_000_000)
	tick := func() int64 { next += 1_000_000; return next }
	f.data.Version = 1
	f.data.Session = wire.SessionInfo{ID: "ses_1", Title: "T", TimeCreated: tick(), TimeUpdated: tick()}
	f.times = append(f.times, f.data.Session.TimeCreated, f.data.Session.TimeUpdated)
	n := rapid.IntRange(0, 5).Draw(rt, "messages")
	for i := 0; i < n; i++ {
		role := rapid.SampledFrom([]string{"user", "assistant"}).Draw(rt, "role")
		m := wire.MessageWithParts{Message: wire.Message{ID: fmt.Sprintf("m%d", i), SessionID: "ses_1", Seq: int64(i), Role: role, TimeCreated: tick()}}
		f.times = append(f.times, m.Message.TimeCreated)
		for j := 0; j < rapid.IntRange(0, 4).Draw(rt, "parts"); j++ {
			p := wire.Part{ID: fmt.Sprintf("p%d_%d", i, j), MessageID: m.Message.ID, SessionID: "ses_1", Ordinal: j, TimeCreated: tick(), TimeUpdated: tick()}
			mk := fmt.Sprintf("%d_%d", i, j)
			switch rapid.IntRange(0, 2).Draw(rt, "type") {
			case 0:
				p.Type = wire.PartText
				p.Data = json.RawMessage(fmt.Sprintf(`{"text":"TEXT_%s"}`, mk))
				f.texts = append(f.texts, "TEXT_"+mk)
			case 1:
				p.Type = wire.PartReasoning
				p.Data = json.RawMessage(fmt.Sprintf(`{"text":"THINK_%s"}`, mk))
				f.think = append(f.think, "THINK_"+mk)
			default:
				p.Type = wire.PartTool
				p.CallID = "c" + mk
				p.Data = json.RawMessage(fmt.Sprintf(`{"tool":"bash","status":"completed","input":{"cmd":"TOOLIN_%s"},"output":"TOOLOUT_%s"}`, mk, mk))
				f.details = append(f.details, "TOOLIN_"+mk, "TOOLOUT_"+mk)
			}
			m.Parts = append(m.Parts, p)
		}
		f.data.Messages = append(f.data.Messages, m)
	}
	return f
}

func drawPropExportOptions(rt *rapid.T) ExportOptions {
	return ExportOptions{
		Format:     rapid.SampledFrom([]string{ExportMarkdown, ExportJSON}).Draw(rt, "format"),
		Thinking:   rapid.Bool().Draw(rt, "thinking"),
		ToolDetail: rapid.Bool().Draw(rt, "tools"),
		Timestamps: rapid.Bool().Draw(rt, "timestamps"),
	}
}

// propJSON decodes JSON into plain maps and slices for comparison.
func propJSON(rt *rapid.T, b []byte) any {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		rt.Fatalf("not JSON: %v\n%s", err, b)
	}
	return v
}

func propHasKey(v any, keys ...string) bool {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			for _, want := range keys {
				if k == want {
					return true
				}
			}
			if propHasKey(e, keys...) {
				return true
			}
		}
	case []any:
		for _, e := range x {
			if propHasKey(e, keys...) {
				return true
			}
		}
	}
	return false
}

// Feature: bellu-code-tui, Property 71: Export content follows the options
// **Validates: Requirements 21.73, 21.74**
func TestPropExportContentFollowsOptions(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		f := drawPropExport(rt)
		o := drawPropExportOptions(rt)
		out := ExportRender(f.data, o)
		if !reflect.DeepEqual(out, ExportRender(f.data, o)) {
			rt.Fatal("rendering is not deterministic")
		}
		s := string(out)
		for _, m := range f.texts {
			if !strings.Contains(s, m) {
				rt.Fatalf("%+v: text %s is missing", o, m)
			}
		}
		for _, m := range f.think {
			if strings.Contains(s, m) != o.Thinking {
				rt.Fatalf("%+v: reasoning %s present=%v", o, m, !o.Thinking)
			}
		}
		for _, m := range f.details {
			if strings.Contains(s, m) != o.ToolDetail {
				rt.Fatalf("%+v: tool detail %s present=%v", o, m, !o.ToolDetail)
			}
		}
		if o.Format == ExportJSON {
			doc := propJSON(rt, out)
			if propHasKey(doc, "time_created", "time_updated", "time_completed") != o.Timestamps {
				rt.Fatalf("%+v: time keys present=%v", o, !o.Timestamps)
			}
			// the JSON parses back to the session messages
			var back struct {
				Messages []wire.MessageWithParts `json:"messages"`
			}
			if err := json.Unmarshal(out, &back); err != nil {
				rt.Fatalf("parse: %v", err)
			}
			if len(back.Messages) != len(f.data.Messages) {
				rt.Fatalf("%d messages, want %d", len(back.Messages), len(f.data.Messages))
			}
			want := make([]wire.MessageWithParts, len(f.data.Messages))
			for i, m := range f.data.Messages {
				want[i] = wire.MessageWithParts{Message: m.Message, Parts: []wire.Part{}}
				if !o.Timestamps {
					want[i].Message.TimeCreated = 0
				}
				for _, p := range m.Parts {
					if !keepPart(p, o) {
						continue
					}
					if !o.Timestamps {
						p.TimeCreated, p.TimeUpdated = 0, 0
					}
					want[i].Parts = append(want[i].Parts, p)
				}
			}
			wb, _ := json.Marshal(want)
			gb, _ := json.Marshal(back.Messages)
			if !reflect.DeepEqual(propJSON(rt, wb), propJSON(rt, gb)) {
				rt.Fatalf("%+v: messages differ\nwant %s\ngot  %s", o, wb, gb)
			}
			return
		}
		for _, ts := range f.times {
			if strings.Contains(s, stamp(ts)) != o.Timestamps {
				rt.Fatalf("%+v: timestamp %s present=%v", o, stamp(ts), !o.Timestamps)
			}
		}
	})
}
