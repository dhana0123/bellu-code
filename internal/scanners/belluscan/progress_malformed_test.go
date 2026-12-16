package belluscan

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"pgregory.net/rapid"
)

// warnCapture is a slog.Handler that records every record's message and attrs.
type warnCapture struct {
	mu   sync.Mutex
	recs []map[string]string
}

func (h *warnCapture) Enabled(context.Context, slog.Level) bool { return true }
func (h *warnCapture) WithAttrs([]slog.Attr) slog.Handler       { return h }
func (h *warnCapture) WithGroup(string) slog.Handler            { return h }
func (h *warnCapture) Handle(_ context.Context, r slog.Record) error {
	m := map[string]string{"level": r.Level.String(), "msg": r.Message}
	r.Attrs(func(a slog.Attr) bool { m[a.Key] = a.Value.String(); return true })
	h.mu.Lock()
	h.recs = append(h.recs, m)
	h.mu.Unlock()
	return nil
}

// malformedLine draws a line that ParseProgressLine must reject. No line
// contains \n or \r and none is blank.
func malformedLine() *rapid.Generator[string] {
	return rapid.Custom(func(t *rapid.T) string {
		switch rapid.IntRange(0, 6).Draw(t, "kind") {
		case 0: // garbage
			g := rapid.StringMatching(`[^\r\n]{0,40}`).Draw(t, "garbage")
			return "#" + g
		case 1: // truncated JSON
			full := `{"schema_version":1,"type":"progress","ts":"2024-01-01T00:00:00Z","percent":50}`
			n := rapid.IntRange(1, len(full)-1).Draw(t, "cut")
			return full[:n]
		case 2: // wrong schema version
			v := rapid.SampledFrom([]int{0, 2, 3, -1, 99}).Draw(t, "ver")
			return fmt.Sprintf(`{"schema_version":%d,"type":"progress","ts":"t","percent":10}`, v)
		case 3: // unknown type
			ty := rapid.StringMatching(`[a-z]{1,8}`).Filter(func(s string) bool {
				return s != "progress" && s != "event"
			}).Draw(t, "type")
			return fmt.Sprintf(`{"schema_version":1,"type":%q,"ts":"t","percent":10}`, ty)
		case 4: // unknown event kind
			k := rapid.StringMatching(`[a-z_]{1,10}`).Filter(func(s string) bool {
				switch s {
				case EventEngineStart, EventEngineEnd, EventFile, EventWarning:
					return false
				}
				return true
			}).Draw(t, "kind")
			return fmt.Sprintf(`{"schema_version":1,"type":"event","ts":"t","event":{"kind":%q,"engine":"e"}}`, k)
		case 5: // missing fields
			return rapid.SampledFrom([]string{
				`{"schema_version":1,"type":"progress","ts":"t"}`,
				`{"schema_version":1,"type":"progress","ts":"t","percent":101}`,
				`{"schema_version":1,"type":"progress","ts":"t","percent":-1}`,
				`{"schema_version":1,"type":"event","ts":"t"}`,
				`{"schema_version":1,"type":"event","ts":"t","event":{"kind":"engine_start"}}`,
				`{"schema_version":1,"type":"event","ts":"t","event":{"kind":"engine_end","engine":"e","status":"bogus"}}`,
				`{"schema_version":1,"type":"event","ts":"t","event":{"kind":"file"}}`,
				`{"type":"progress","ts":"t","percent":5}`,
				`{}`,
			}).Draw(t, "missing")
		default: // JSON of wrong shape
			return rapid.SampledFrom([]string{`[]`, `null`, `42`, `"x"`, `true`}).Draw(t, "shape")
		}
	})
}

// validLine draws a line that ParseProgressLine accepts; id makes it unique.
func validLine(t *rapid.T, id int) string {
	switch rapid.IntRange(0, 3).Draw(t, "vkind") {
	case 0:
		return fmt.Sprintf(`{"schema_version":1,"type":"progress","ts":"t%d","percent":%d}`, id, rapid.IntRange(0, 100).Draw(t, "pct"))
	case 1:
		return fmt.Sprintf(`{"schema_version":1,"type":"event","ts":"t%d","event":{"kind":"engine_start","engine":"e"}}`, id)
	case 2:
		return fmt.Sprintf(`{"schema_version":1,"type":"event","ts":"t%d","event":{"kind":"file","path":"a/b.go"}}`, id)
	default:
		return fmt.Sprintf(`{"schema_version":1,"type":"event","ts":"t%d","event":{"kind":"warning","message":"m"}}`, id)
	}
}

// Feature: project-scan-dashboard, Property 16: Malformed lines are discarded without aborting the scan
//
// **Validates: Requirements 6.3**
func TestProperty_MalformedLinesDiscarded(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(0, 30).Draw(t, "n")
		var lines []string
		var wantValid []string // ts of valid lines in order
		wantBad := 0
		for i := 0; i < n; i++ {
			if rapid.Bool().Draw(t, "isValid") {
				l := validLine(t, i)
				lines = append(lines, l)
				wantValid = append(wantValid, fmt.Sprintf("t%d", i))
			} else {
				lines = append(lines, malformedLine().Draw(t, "bad"))
				wantBad++
			}
		}
		input := strings.Join(lines, "\n")
		if len(lines) > 0 && rapid.Bool().Draw(t, "trailingNL") {
			input += "\n"
		}

		h := &warnCapture{}
		var got []string
		c := &Coordinator{
			log: slog.New(h),
			o: Options{OnProgress: func(scanID string, pl ProgressLine) {
				if scanID != "scan-xyz" {
					t.Errorf("OnProgress scanID = %q", scanID)
				}
				got = append(got, pl.TS)
			}},
		}
		c.readProgress(strings.NewReader(input), "scan-xyz")

		if strings.Join(got, ",") != strings.Join(wantValid, ",") {
			t.Fatalf("applied lines = %v, want %v", got, wantValid)
		}
		if len(h.recs) != wantBad {
			t.Fatalf("warnings = %d, want %d (%v)", len(h.recs), wantBad, h.recs)
		}
		for _, r := range h.recs {
			if r["scan_id"] != "scan-xyz" || r["level"] != slog.LevelWarn.String() {
				t.Fatalf("bad warning record: %v", r)
			}
		}
	})
}
