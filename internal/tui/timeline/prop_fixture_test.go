package timeline

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
	"pgregory.net/rapid"
)

// fxItem is one reduced row: its kind and id.
type fxItem struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

type fxSession struct {
	Name    string `json:"name"`
	Options struct {
		Grouping  string `json:"grouping"`
		Verbosity string `json:"verbosity"`
	} `json:"options"`
	OpenCallIDs []string               `json:"openCallIds"`
	Messages    []wire.Message         `json:"messages"`
	Parts       map[string][]wire.Part `json:"parts"`
}

// Row kind mapping between the Go builder and the web row builder
// (web/packages/app/src/session/logic/rows.ts). The web fixtures are the oracle.
//
//	Go kind                      web kind
//	assistant_text               text
//	reasoning                    thought
//	tool                         tool
//	tool_group                   exploration
//	activity                     activity
//	status (part notice)         notice
//	error  (part notice)         notice
//	status (part compaction)     compaction
//	status (part finish)         finish
//	generic (part attachment)    attachment
//
// Not compared, by design:
//   - user rows: the web builds rows per assistant turn; user messages are
//     separate turns.
//   - message-level error rows (no source part): the web renders them outside
//     the part rows.
//   - empty, diff and generic rows of unknown part types: the Go timeline shows
//     them (Requirements 4.2 and 4.15); the web row builder drops them.
//   - Go row ids are "<message>/<part>"; the web key is the first part id.
func fxKind(r Row) (string, bool) {
	if len(r.Parts) == 0 {
		return "", false
	}
	switch r.Kind {
	case RowAssistantText:
		return "text", true
	case RowReasoning:
		return "thought", true
	case RowTool:
		return "tool", true
	case RowToolGroup:
		return "exploration", true
	case RowActivity:
		return "activity", true
	case RowStatus, RowError:
		if t := r.Parts[0].Type; t == "notice" || t == "compaction" || t == "finish" {
			return t, true
		}
	case RowAttachment:
		if r.TypeName == "attachment" {
			return "attachment", true
		}
	}
	return "", false
}

func fxLoad(t testing.TB) (map[string]fxSession, map[string][]fxItem) {
	t.Helper()
	dir := filepath.Join("..", "fixtures")
	files, err := filepath.Glob(filepath.Join(dir, "sessions", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no session fixtures in %s: %v", dir, err)
	}
	sessions := map[string]fxSession{}
	want := map[string][]fxItem{}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		var s fxSession
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &s); err != nil {
			t.Fatalf("fixture session %s: %v", name, err)
		}
		raw, err = os.ReadFile(filepath.Join(dir, name+".rows.json"))
		if err != nil {
			t.Fatalf("fixture session %s: %v", name, err)
		}
		var w []fxItem
		if err := json.Unmarshal(raw, &w); err != nil {
			t.Fatalf("fixture session %s rows: %v", name, err)
		}
		sessions[name], want[name] = s, w
	}
	return sessions, want
}

func fxRows(s fxSession) []fxItem {
	var msgs []*store.MessageState
	for _, m := range s.Messages {
		ms := &store.MessageState{Meta: m}
		for _, p := range s.Parts[m.ID] {
			ms.Parts = append(ms.Parts, store.PartState{Part: p})
		}
		msgs = append(msgs, ms)
	}
	opts := RowOpts{Grouping: Grouping(s.Options.Grouping), Verbosity: s.Options.Verbosity, OpenCallIDs: map[string]bool{}}
	for _, id := range s.OpenCallIDs {
		opts.OpenCallIDs[id] = true
	}
	role := map[string]string{}
	for _, m := range s.Messages {
		role[m.ID] = m.Role
	}
	var got []fxItem
	for _, r := range BuildRows(msgs, opts) {
		if role[r.MessageID] == "user" {
			continue
		}
		if k, ok := fxKind(r); ok {
			got = append(got, fxItem{Kind: k, ID: r.Parts[0].ID})
		}
	}
	return got
}

func fxDiff(name string, got, want []fxItem) string {
	for i := 0; i < len(got) || i < len(want); i++ {
		switch {
		case i >= len(got):
			return "session " + name + ": missing row " + want[i].Kind + ":" + want[i].ID
		case i >= len(want):
			return "session " + name + ": extra row " + got[i].Kind + ":" + got[i].ID
		case got[i] != want[i]:
			return "session " + name + ": row " + strconv.Itoa(i) + " got " + got[i].Kind + ":" + got[i].ID +
				" want " + want[i].Kind + ":" + want[i].ID
		}
	}
	return ""
}

func TestFixtureRowsDeterministic(t *testing.T) {
	sessions, want := fxLoad(t)
	for name, s := range sessions {
		if d := fxDiff(name, fxRows(s), want[name]); d != "" {
			t.Error(d)
		}
	}
}

// Feature: bellu-code-tui, Property 49: Timeline row types and destinations match the Web_App fixtures
// **Validates: Requirements 16.7, 10.1**
func TestFxPropRowsMatchFixtures(t *testing.T) {
	sessions, want := fxLoad(t)
	var names []string
	for n := range sessions {
		names = append(names, n)
	}
	sort.Strings(names)
	termtest.Check(t, func(rt *rapid.T) {
		subset := rapid.SliceOfNDistinct(rapid.SampledFrom(names), 1, len(names), func(s string) string { return s }).Draw(rt, "sessions")
		for _, n := range subset {
			if d := fxDiff(n, fxRows(sessions[n]), want[n]); d != "" {
				rt.Fatal(d)
			}
		}
	})
}
