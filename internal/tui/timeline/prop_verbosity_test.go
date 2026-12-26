package timeline

import (
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// vbMessages draws a conversation: user messages, and assistant messages with
// text, thoughts, notices and tools of every status, in turns.
func vbMessages(t *rapid.T) []*store.MessageState {
	tools := []string{"bash", "edit", "read", "grep", "glob", "question", "skill", "task", "websearch", "write"}
	statuses := []string{"completed", "completed", "error", "running", "awaiting_permission"}
	var msgs []*store.MessageState
	pid := 0
	nextPart := func(typ, data string) store.PartState {
		pid++
		return store.PartState{Part: wire.Part{ID: "p" + strconv.Itoa(pid), Type: typ, Data: []byte(data)}}
	}
	for i, n := 0, rapid.IntRange(1, 6).Draw(t, "messages"); i < n; i++ {
		id := "m" + strconv.Itoa(i)
		if rapid.IntRange(0, 4).Draw(t, "role") == 0 {
			msgs = append(msgs, &store.MessageState{
				Meta:  wire.Message{ID: id, Role: "user"},
				Parts: []store.PartState{nextPart("text", `{"text":"go"}`)},
			})
			continue
		}
		m := &store.MessageState{Meta: wire.Message{ID: id, Role: "assistant", TurnID: rapid.SampledFrom([]string{"t1", "t2", ""}).Draw(t, "turn")}}
		for j, np := 0, rapid.IntRange(0, 8).Draw(t, "parts"); j < np; j++ {
			switch rapid.IntRange(0, 5).Draw(t, "part") {
			case 0:
				m.Parts = append(m.Parts, nextPart("text", `{"text":"hello"}`))
			case 1:
				m.Parts = append(m.Parts, nextPart("reasoning", `{"text":"think"}`))
			case 2:
				m.Parts = append(m.Parts, nextPart("notice", `{"text":"note","level":"info"}`))
			default:
				m.Parts = append(m.Parts, nextPart("tool", `{"tool":"`+rapid.SampledFrom(tools).Draw(t, "tool")+`","status":"`+rapid.SampledFrom(statuses).Draw(t, "status")+`"}`))
			}
		}
		msgs = append(msgs, m)
	}
	return msgs
}

func vbPartIDs(rows []Row) []string {
	var ids []string
	for _, r := range rows {
		for _, p := range r.Parts {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

var vbNumber = regexp.MustCompile(`\d+`)

// Feature: bellu-code-tui, Property 84: Verbosity levels filter consistently
// **Validates: Requirements 22.6, 22.7, 22.8**
func TestPropVerbosityLevelsFilterConsistently(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		msgs := vbMessages(t)
		opts := RowOpts{Grouping: rapid.SampledFrom([]Grouping{GroupAuto, GroupNone}).Draw(t, "grouping")}
		rows := BuildRows(msgs, opts)
		ctx := RowCtx{Messages: msgs, Opts: opts}
		before := vbPartIDs(rows)

		// medium returns the rows unchanged.
		if got := ApplyVerbosity(rows, VerbosityMedium, ctx); !reflect.DeepEqual(got, rows) {
			t.Fatalf("medium changed the rows")
		}

		// high shows every part medium shows, with the groups expanded.
		if got := ApplyVerbosity(rows, VerbosityHigh, ctx); !reflect.DeepEqual(got, rows) {
			t.Fatalf("high changed the rows")
		}
		perRow := store.ExpandState{Rows: map[string]bool{}}
		for _, r := range rows {
			perRow.Rows[r.ID] = rapid.Bool().Draw(t, "choice")
		}
		hi := ExpandForVerbosity(perRow, VerbosityHigh, rows)
		lo := ExpandForVerbosity(hi, VerbosityMedium, rows)
		for _, r := range rows {
			switch r.Kind {
			case RowReasoning, RowTool, RowToolGroup:
				if !IsExpanded(hi, r) {
					t.Fatalf("high leaves the %s row %s collapsed", r.Kind, r.ID)
				}
				if IsExpanded(lo, r) {
					t.Fatalf("medium keeps the %s row %s expanded", r.Kind, r.ID)
				}
			}
		}

		// low folds runs into Activity_Summary rows without losing a part.
		low := ApplyVerbosity(rows, VerbosityLow, ctx)
		if after := vbPartIDs(low); !reflect.DeepEqual(after, before) {
			t.Fatalf("low changed the parts: %v -> %v", before, after)
		}
		var plain, plainLow []string
		for _, r := range rows {
			if foldable(r, opts) {
				continue
			}
			plain = append(plain, r.ID)
		}
		for _, r := range low {
			if r.Kind != RowActivity {
				plainLow = append(plainLow, r.ID)
			}
		}
		if !reflect.DeepEqual(plain, plainLow) {
			t.Fatalf("low changed the rows that do not fold: %v -> %v", plain, plainLow)
		}
		SetChildRenderer(func(row Row, _ RowRenderCtx) []string {
			var out []string
			for _, p := range row.Parts {
				out = append(out, "part "+p.ID)
			}
			return out
		})
		t.Cleanup(func() { SetChildRenderer(nil) })
		for _, r := range low {
			if r.Kind != RowActivity {
				continue
			}
			if len(r.Parts) == 0 || len(r.Children) == 0 {
				t.Fatalf("empty summary %+v", r)
			}
			collapsed := 0
			for _, c := range r.Children {
				collapsed += len(c.Parts)
			}
			c := CountActivity(r.Parts)
			if c.Total() != collapsed || collapsed != len(r.Parts) {
				t.Fatalf("summary counts %d, collapsed parts %d, row parts %d", c.Total(), collapsed, len(r.Parts))
			}
			sum := 0
			for _, n := range vbNumber.FindAllString(c.Text(), -1) {
				v, _ := strconv.Atoi(n)
				sum += v
			}
			if sum != collapsed {
				t.Fatalf("the text %q adds up to %d, %d parts collapsed", c.Text(), sum, collapsed)
			}
			// Expanding the summary shows exactly those parts, in order.
			lines := ActivityLines(r, RowRenderCtx{Width: 80, Expanded: true})
			var shown []string
			for _, l := range lines[1:] {
				shown = append(shown, strings.TrimPrefix(strings.TrimSpace(l), "part "))
			}
			var want []string
			for _, p := range r.Parts {
				want = append(want, p.ID)
			}
			if !reflect.DeepEqual(shown, want) {
				t.Fatalf("expanded summary shows %v, want %v", shown, want)
			}
		}

		// Cycling three times returns the starting level.
		start := rapid.SampledFrom([]string{"low", "medium", "high"}).Draw(t, "start")
		l := start
		for range 3 {
			l = NextVerbosity(l)
		}
		if l != start {
			t.Fatalf("three cycles from %s ended at %s", start, l)
		}
	})
}
