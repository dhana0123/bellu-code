// Keymap_Check (Requirement 14): compares internal/tui/parity/keymap_ref.json
// with the default bindings of internal/tui/keys.
package keymap

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
)

// RefPath and RequirementsPath are relative to the repository root.
const (
	RefPath          = "internal/tui/parity/keymap_ref.json"
	RequirementsPath = ".kiro/specs/tui-reference-consistency/requirements.md"
)

// Deviation is one entry of the Deviations_List.
type Deviation struct {
	ID       string `json:"id"`
	Area     string `json:"area"`
	Behavior string `json:"behavior"`
	Reason   string `json:"reason"`
}

// Entry is one action in one context.
type Entry struct {
	ID        string   `json:"id"`
	Context   string   `json:"context"`
	Title     string   `json:"title"`
	Reference []string `json:"reference"`
	Bellu     []string `json:"bellu"`
	Deviation string   `json:"deviation,omitempty"`
}

// Ref is the Keymap_Reference.
type Ref struct {
	Deviations []Deviation `json:"deviations"`
	Actions    []Entry     `json:"actions"`
}

// current returns the default entries from internal/tui/keys. The platform
// dependent chords are fixed: suspend is ctrl+z and the Composer undo does not
// take ctrl+z, so the result is the same on every platform (Deviation D14).
func current() []Entry {
	titles := map[keys.Action]string{}
	for _, in := range keys.Registry() {
		titles[in.Action] = in.Title
	}
	var out []Entry
	for _, b := range keys.Defaults() {
		var cs []string
		for _, s := range b.Seqs {
			c := s.String()
			if b.Action == keys.ActComposerUndo && c == "ctrl+z" {
				continue
			}
			cs = append(cs, c)
		}
		if b.Action == keys.ActSuspend {
			cs = []string{"ctrl+z"}
		}
		if cs == nil {
			cs = []string{}
		}
		out = append(out, Entry{ID: string(b.Action), Context: string(b.Ctx), Title: titles[b.Action], Bellu: cs})
	}
	return out
}

func key(id, ctx string) string { return id + " [" + ctx + "]" }

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

var devRow = regexp.MustCompile(`(?m)^\| (D\d+) \| ([^|]*)\| ([^|]*)\| ([^|]*)\|`)

// requirementDeviations reads the Deviations table of requirements.md. It
// returns nil when the file does not exist.
func requirementDeviations(root string) ([]Deviation, error) {
	data, err := os.ReadFile(filepath.Join(root, RequirementsPath))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s := string(data)
	if i := strings.Index(s, "\n## Deviations"); i >= 0 {
		s = s[i:]
	}
	var out []Deviation
	for _, m := range devRow.FindAllStringSubmatch(s, -1) {
		out = append(out, Deviation{ID: m[1], Area: strings.TrimSpace(m[2]), Behavior: strings.TrimSpace(m[3]), Reason: strings.TrimSpace(m[4])})
	}
	return out, nil
}

// Check returns one message per problem; none means the check passes.
func Check(root string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(root, RefPath))
	if err != nil {
		return nil, err
	}
	var ref Ref
	if err := json.Unmarshal(data, &ref); err != nil {
		return nil, fmt.Errorf("%s: %w", RefPath, err)
	}
	var fails []string
	devs := map[string]bool{}
	for _, d := range ref.Deviations {
		devs[d.ID] = true
	}
	reqDevs, err := requirementDeviations(root)
	if err != nil {
		return nil, err
	}
	if reqDevs != nil {
		inReq := map[string]bool{}
		for _, d := range reqDevs {
			inReq[d.ID] = true
			if !devs[d.ID] {
				fails = append(fails, "deviation "+d.ID+" is in the Deviations_List of requirements.md but not in keymap_ref.json")
			}
		}
		for _, d := range ref.Deviations {
			if !inReq[d.ID] {
				fails = append(fails, "deviation "+d.ID+" is in keymap_ref.json but not in the Deviations_List of requirements.md")
			}
		}
	}
	have := map[string]Entry{}
	for _, e := range ref.Actions {
		have[key(e.ID, e.Context)] = e
	}
	cur := current()
	seen := map[string]bool{}
	for _, c := range cur {
		k := key(c.ID, c.Context)
		seen[k] = true
		e, ok := have[k]
		if !ok {
			fails = append(fails, "action "+k+" has no entry in keymap_ref.json")
			continue
		}
		if !equal(e.Bellu, c.Bellu) {
			fails = append(fails, fmt.Sprintf("action %s: keymap_ref.json lists Bellu chords %v, the defaults are %v", k, e.Bellu, c.Bellu))
		}
		if e.Title != c.Title {
			fails = append(fails, fmt.Sprintf("action %s: title %q in keymap_ref.json, %q in the Command_Palette", k, e.Title, c.Title))
		}
		if e.Deviation != "" && !devs[e.Deviation] {
			fails = append(fails, fmt.Sprintf("action %s: deviation %s is not in the Deviations_List", k, e.Deviation))
		}
		if e.Deviation == "" && !equal(e.Reference, c.Bellu) {
			fails = append(fails, fmt.Sprintf("action %s context %s: reference chords %v differ from Bellu chords %v and the entry has no deviation id", e.ID, e.Context, e.Reference, c.Bellu))
		}
	}
	for _, e := range ref.Actions {
		if !seen[key(e.ID, e.Context)] {
			fails = append(fails, "entry "+key(e.ID, e.Context)+" in keymap_ref.json has no action in internal/tui/keys")
		}
	}
	return fails, nil
}

// Main runs the check and prints the problems; the exit status is 0 when all
// checks pass.
func Main(root string, stdout, stderr io.Writer) int {
	fails, err := Check(root)
	if err != nil {
		fmt.Fprintln(stderr, "tuicheck keymap:", err)
		return 2
	}
	for _, f := range fails {
		fmt.Fprintln(stderr, f)
	}
	if len(fails) > 0 {
		fmt.Fprintf(stderr, "keymap check failed: %d problem(s)\n", len(fails))
		return 1
	}
	fmt.Fprintf(stdout, "keymap check passed: %d actions\n", len(current()))
	return 0
}

// Write rewrites keymap_ref.json from the defaults. An existing entry keeps its
// reference chords and deviation id, a new entry takes the Bellu chords as its
// reference chords, and the Deviations_List is copied from requirements.md.
func Write(root string) error {
	var old Ref
	if data, err := os.ReadFile(filepath.Join(root, RefPath)); err == nil {
		if err := json.Unmarshal(data, &old); err != nil {
			return err
		}
	}
	prev := map[string]Entry{}
	for _, e := range old.Actions {
		prev[key(e.ID, e.Context)] = e
	}
	devs, err := requirementDeviations(root)
	if err != nil {
		return err
	}
	if devs == nil {
		devs = old.Deviations
	}
	ref := Ref{Deviations: devs}
	for _, c := range current() {
		if p, ok := prev[key(c.ID, c.Context)]; ok {
			c.Reference, c.Deviation = p.Reference, p.Deviation
		} else {
			c.Reference = append([]string{}, c.Bellu...)
		}
		ref.Actions = append(ref.Actions, c)
	}
	data, err := json.MarshalIndent(ref, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, RefPath), append(data, '\n'), 0o644)
}
