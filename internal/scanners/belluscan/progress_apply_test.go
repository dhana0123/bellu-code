package belluscan

import (
	"encoding/json"
	"testing"

	"pgregory.net/rapid"
)

// Feature: project-scan-dashboard, Property 15: Adapter parses and forwards valid lines
// **Validates: Requirements 6.2**
func TestParseApplyValidLinesProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		engines := rapid.SampledFrom([]string{"sast", "secrets", "vuln", "iac"})
		lineGen := rapid.Custom(func(t *rapid.T) ProgressLine {
			pl := ProgressLine{SchemaVersion: 1, TS: "2024-01-02T03:04:05Z"}
			switch rapid.IntRange(0, 4).Draw(t, "kind") {
			case 0:
				pl.Type = "progress"
				p := rapid.IntRange(0, 100).Draw(t, "pct")
				pl.Percent = &p
			case 1:
				pl.Type = "event"
				pl.Event = &ScanEventWire{Kind: EventEngineStart, Engine: engines.Draw(t, "engine")}
			case 2:
				pl.Type = "event"
				pl.Event = &ScanEventWire{
					Kind:    EventEngineEnd,
					Engine:  engines.Draw(t, "engine"),
					Status:  rapid.SampledFrom([]string{"ran", "skipped", "failed"}).Draw(t, "status"),
					Message: rapid.StringMatching(`[a-z ]{0,12}`).Draw(t, "reason"),
				}
			case 3:
				pl.Type = "event"
				pl.Event = &ScanEventWire{Kind: EventFile, Path: rapid.StringMatching(`[a-z/]{1,20}\.go`).Draw(t, "path")}
			default:
				pl.Type = "event"
				pl.Event = &ScanEventWire{Kind: EventWarning, Message: rapid.StringMatching(`[a-z ]{0,20}`).Draw(t, "msg")}
			}
			return pl
		})
		lines := rapid.SliceOfN(lineGen, 0, 300).Draw(t, "lines")

		s := newMemStore()
		s.BeginScan("a")

		maxPct, hasPct := 0, false
		var wantEvents []ScanEventWire
		wantEngines := map[string]ScanEventWire{}
		wantFile := ""
		for _, l := range lines {
			raw, err := json.Marshal(l)
			if err != nil {
				t.Fatal(err)
			}
			pl, ok := ParseProgressLine(raw)
			if !ok {
				t.Fatalf("valid line rejected: %s", raw)
			}
			s.ApplyProgress("a", pl)

			if l.Percent != nil {
				if !hasPct || *l.Percent > maxPct {
					maxPct = *l.Percent
				}
				hasPct = true
			}
			if l.Event != nil {
				wantEvents = append(wantEvents, *l.Event)
				switch l.Event.Kind {
				case EventEngineEnd:
					wantEngines[l.Event.Engine] = *l.Event
				case EventFile:
					wantFile = l.Event.Path
				}
			}
		}

		snap, ok := s.Snapshot("a", 0)
		if !ok {
			t.Fatal("scan missing")
		}
		if snap.HasPercent != hasPct || snap.Percent != maxPct {
			t.Fatalf("percent got %d/%v want %d/%v", snap.Percent, snap.HasPercent, maxPct, hasPct)
		}
		if len(snap.Events) != len(wantEvents) {
			t.Fatalf("events got %d want %d", len(snap.Events), len(wantEvents))
		}
		for i, e := range snap.Events {
			w := wantEvents[i]
			if e.Seq != uint64(i+1) || e.Kind != w.Kind || e.Engine != w.Engine || e.File != w.Path ||
				e.Status != w.Status || e.Message != w.Message {
				t.Fatalf("event %d mismatch: got %+v want %+v", i, e, w)
			}
		}
		if len(snap.Engines) != len(wantEngines) {
			t.Fatalf("engines got %v want %v", snap.Engines, wantEngines)
		}
		for _, e := range snap.Engines {
			w, ok := wantEngines[e.Name]
			if !ok || e.Status != w.Status || e.Reason != w.Message {
				t.Fatalf("engine %s mismatch: got %+v want %+v", e.Name, e, w)
			}
		}
		if snap.CurrentFile != wantFile {
			t.Fatalf("current file got %q want %q", snap.CurrentFile, wantFile)
		}
	})
}
