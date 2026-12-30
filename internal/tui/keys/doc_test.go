package keys

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"
)

var updateDoc = flag.Bool("update-doc", false, "rewrite docs/tui-keybindings.md")

const docPath = "../../../docs/tui-keybindings.md"

// renderDoc builds the keybinding page from the default table and Migration.
func renderDoc() string {
	var b strings.Builder
	b.WriteString("# Bellu Code TUI keybindings\n\n")
	b.WriteString("This page is generated from the default table in `internal/tui/keys`\n")
	b.WriteString("(`go test ./internal/tui/keys -run TestDocUpToDate -update-doc`).\n\n")
	b.WriteString("`<leader>` is `ctrl+x`. Every chord in a list runs the action. A user binding in the\n")
	b.WriteString("configuration replaces the whole list of that action. An action without a default\n")
	b.WriteString("chord is reachable from the command palette and can still be bound by the user.\n\n")
	b.WriteString("## Default keybindings\n\n| Action | Id | Context | Chords |\n|---|---|---|---|\n")
	ctxs := map[Action][]string{}
	chords := map[Action][]string{}
	for _, d := range Defaults() {
		ctxs[d.Action] = appendUniq(ctxs[d.Action], string(d.Ctx))
		for _, s := range d.Seqs {
			chords[d.Action] = appendUniq(chords[d.Action], s.String())
		}
	}
	for _, in := range Registry() {
		ch := "palette only"
		if len(chords[in.Action]) > 0 {
			ch = "`" + strings.Join(chords[in.Action], "`, `") + "`"
		}
		fmt.Fprintf(&b, "| %s | `%s` | %s | %s |\n", in.Title, in.Action, strings.Join(ctxs[in.Action], ", "), ch)
	}
	rows := Migration()
	b.WriteString("\n## Migration: changed defaults\n\n")
	b.WriteString("Saved user keybindings stay valid and keep replacing the defaults of their action.\n")
	b.WriteString("Only actions that rely on the default chord change.\n\n")
	b.WriteString("| Action | Old chords | New chords | Note |\n|---|---|---|---|\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", r.Title, codeList(r.Old, "none"), codeList(r.New, "palette only"), strings.Join(r.Now, "; "))
	}
	return b.String()
}

func codeList(l []string, empty string) string {
	if len(l) == 0 {
		return empty
	}
	return "`" + strings.Join(l, "`, `") + "`"
}

func appendUniq(l []string, s string) []string {
	if containsStr(l, s) {
		return l
	}
	return append(l, s)
}

func TestDocUpToDate(t *testing.T) {
	want := renderDoc()
	if *updateDoc {
		if err := os.WriteFile(docPath, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatal("docs/tui-keybindings.md is out of date; run go test ./internal/tui/keys -run TestDocUpToDate -update-doc")
	}
}
