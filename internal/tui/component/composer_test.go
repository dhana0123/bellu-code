package component

import (
	"errors"
	"github.com/dhana0123/bellu-code/internal/tui/term"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/composer"
)

// Requirements 5.4, 5.5: the slash popup lists the Core commands including
// skills, filters them, and the navigation keys work, in both views.
func TestSlashPopupInSessionAndHome(t *testing.T) {
	for name, route := range map[string]rigOpts{"session": {route: session1()}, "home": {}} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, route)
			r.typ("/")
			r.want("/init", "/review", "/compact", "Review the changes")
			r.typ("r") // filters within the same frame
			r.want("/review")
			r.wantNot("/init  ")
			r.typ("x")
			r.want("No matches")
			r.h.Send(tea.KeyPressMsg{Code: tea.KeyBackspace})
			r.h.Send(tea.KeyPressMsg{Code: tea.KeyBackspace})
			r.up() // wraps
			r.down()
			r.tab() // accepts the selection
			if got := r.composerText(); got != "/compact " && got != "/init " && got != "/review " {
				t.Fatalf("composer after tab = %q", got)
			}
			r.wantNot("Review the changes")
		})
	}
	r := newRig(t, rigOpts{route: session1()})
	r.typ("/")
	r.down()
	r.enter() // enter accepts the highlighted row
	if got := r.composerText(); got != "/review " {
		t.Fatalf("enter should accept the second command, got %q", got)
	}
	r.press(tea.KeyBackspace, 0)
	r.press(tea.KeyBackspace, 0)
	r.typ("/")
	r.wantNot("Create AGENTS.md") // closed once the first character is not a slash
	r.esc()
	if r.composerText() == "" {
		t.Fatal("esc must not clear the text")
	}
}

func TestSlashPopupEscClosesAndKeepsText(t *testing.T) {
	r := newRig(t, rigOpts{route: session1()})
	r.typ("/i")
	r.want("/init")
	r.esc()
	r.wantNot("Create AGENTS.md")
	if got := r.composerText(); got != "/i" {
		t.Fatalf("esc changed the text: %q", got)
	}
	r.typ("n") // typing again keeps it closed until the trigger changes
	r.wantNot("Create AGENTS.md")
}

func TestSlashCommandTypedInFullRunsThroughTheCore(t *testing.T) {
	r := newRig(t, rigOpts{route: session1()})
	r.typ("/init")
	r.enter()
	if n := len(r.core.calls("POST", "/command")); n != 1 {
		t.Fatalf("command calls = %d", n)
	}
	if got := r.composerText(); got != "" {
		t.Fatalf("input not cleared after the Core accepted: %q", got)
	}
}

// Requirements 5.6, 5.7: the @ popup shows files from the Core search after
// the 50 ms debounce, plus matching agents, and picking one inserts a mention
// that is sent with the prompt.
func TestMentionPopupFilesAndAgents(t *testing.T) {
	r := newRig(t, rigOpts{route: session1()})
	r.typ("look at @ma")
	r.want("@main.go", "@internal/main_test.go")
	found := false
	for _, d := range r.clock.seen() {
		if d == composer.MentionDebounce {
			found = true
		}
	}
	if !found {
		t.Fatalf("search was not debounced by %v: %v", composer.MentionDebounce, r.clock.seen())
	}
	if q := r.core.calls("GET", "/find"); len(q) == 0 || !strings.Contains(q[len(q)-1].Query, "query=ma") {
		t.Fatalf("find calls %+v", q)
	}
	r.enter() // first row
	if got := r.composerText(); got != "look at @main.go" {
		t.Fatalf("composer = %q", got)
	}
	r.enter()
	ps := r.prompts()
	if len(ps) != 1 || ps[0].Text != "look at @main.go" {
		t.Fatalf("prompts %+v", ps)
	}
	if len(ps[0].Files) != 1 || ps[0].Files[0].Kind != "path" || ps[0].Files[0].Path != "main.go" {
		t.Fatalf("mention not sent as a file reference: %+v", ps[0].Files)
	}
}

func TestMentionPopupAgentAndEmptyState(t *testing.T) {
	r := newRig(t, rigOpts{route: session1()})
	r.typ("@pl")
	r.want("@plan (agent)")
	r.tab()
	r.enter()
	ps := r.prompts()
	if len(ps) != 1 || len(ps[0].Agents) != 1 || ps[0].Agents[0] != "plan" {
		t.Fatalf("agent mention not sent: %+v", ps)
	}
	r.typ("@zzz")
	r.want("No matches")
	r.esc()
	r.wantNot("No matches")
}

func TestMentionAtHomeOffersAgentsOnlyUntilThereIsASession(t *testing.T) {
	r := newRig(t, rigOpts{})
	r.typ("@pl")
	r.want("@plan (agent)")
}

// Requirement 5.11: text over five lines collapses into one chip that sends
// the full text.
func TestPasteOverFiveLinesBecomesChipAndSendsFullText(t *testing.T) {
	r := newRig(t, rigOpts{route: session1()})
	long := "l1\nl2\nl3\nl4\nl5\nl6\nl7"
	r.paste(long)
	r.want("[Pasted 7 lines]")
	r.wantNot("l3")
	r.enter()
	ps := r.prompts()
	if len(ps) != 1 || ps[0].Text != long {
		t.Fatalf("full text not sent: %+v", ps)
	}
	r.paste("a\nb\nc")
	r.want("a", "b", "c")
	r.wantNot("[Pasted")
}

func writeTemp(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// Requirements 5.10, 5.2: a pasted image path is uploaded; the chip shows only
// after the upload succeeded; an attachment alone is enough to send.
func TestPastedImagePathUploadsThenShowsChipAndSends(t *testing.T) {
	r := newRig(t, rigOpts{route: session1()})
	p := writeTemp(t, "shot.png", []byte{1, 2, 3})
	r.paste(p)
	ups := r.core.calls("POST", "/upload")
	if len(ups) != 1 || !strings.Contains(ups[0].Body, `"name":"shot.png"`) || !strings.Contains(ups[0].Body, `"mime":"image/png"`) {
		t.Fatalf("upload %+v", ups)
	}
	r.want("[shot.png]")
	r.enter()
	ps := r.prompts()
	if len(ps) != 1 || len(ps[0].Files) != 1 || ps[0].Files[0].Kind != "upload" || ps[0].Files[0].UploadID != "up1" {
		t.Fatalf("attachment not sent: %+v", ps)
	}
}

// Requirement 5.17: a failed or rejected upload leaves no chip and no text.
func TestFailedUploadShowsNoChipAndKeepsInput(t *testing.T) {
	r := newRig(t, rigOpts{route: session1()})
	r.core.failWith("POST", "/upload", 413, "file is too large")
	r.typ("keep ")
	r.paste(writeTemp(t, "big.pdf", []byte("x")))
	r.wantNot("[big.pdf]")
	r.want("file is too large")
	if got := r.composerText(); got != "keep " {
		t.Fatalf("input changed: %q", got)
	}
	// A path that is not a file is pasted as the text it is.
	r2 := newRig(t, rigOpts{route: session1()})
	r2.paste("/no/such/file.png")
	if got := r2.composerText(); got != "/no/such/file.png" {
		t.Fatalf("fallback paste = %q", got)
	}
	if n := len(r2.core.calls("POST", "/upload")); n != 0 {
		t.Fatalf("upload for a missing file: %d", n)
	}
}

// Requirement 5.16: a rejected prompt keeps the text, mentions and chips and
// names the reason.
func TestRejectedPromptKeepsTextMentionsAndChips(t *testing.T) {
	r := newRig(t, rigOpts{route: session1()})
	r.typ("see @main")
	r.enter() // picks the mention
	r.paste("a\nb\nc\nd\ne\nf")
	r.paste(writeTemp(t, "doc.pdf", []byte("x")))
	before := r.composerText()
	r.core.failWith("POST", "/prompt", 422, "model is not available")
	r.enter()
	r.want("model is not available")
	if got := r.composerText(); got != before || !strings.Contains(got, "@main.go") || !strings.Contains(got, "[Pasted 6 lines]") || !strings.Contains(got, "[doc.pdf]") {
		t.Fatalf("composer lost content: %q (was %q)", got, before)
	}
	r.core.clearFail()
	r.enter()
	if got := r.composerText(); got != "" {
		t.Fatalf("composer not cleared after success: %q", got)
	}
}

// Requirement 5.14: while the session is busy the prompt goes to the Core
// queue; a full queue keeps the typed text and shows the Core's reason.
func TestBusySessionQueuesPromptsThroughTheCore(t *testing.T) {
	r := newRig(t, rigOpts{route: session1()})
	in := r.core.sessions[0]
	in.Busy = true
	r.h.Send(sessionUpdated(in))
	r.typ("next step")
	r.enter()
	ps := r.prompts()
	if len(ps) != 1 || ps[0].Delivery != "queue" {
		t.Fatalf("busy prompt not queued: %+v", ps)
	}
	r.typ("one more")
	r.core.failWith("POST", "/prompt", 409, "prompt queue is full (20 queued prompts)")
	r.enter()
	r.want("queue is full")
	if got := r.composerText(); got != "one more" {
		t.Fatalf("typed text lost: %q", got)
	}
}

// Requirement 5.13: the unsent draft is saved 1 s after the last edit and
// restored when the session is opened again.
func TestDraftSavedAfterOneSecondAndRestored(t *testing.T) {
	r := newRig(t, rigOpts{route: session1()})
	r.typ("unsent idea")
	r.h.Advance(900 * time.Millisecond)
	if got := r.files.Draft("s1"); got != "" {
		t.Fatalf("draft saved too early: %q", got)
	}
	r.h.Advance(200 * time.Millisecond)
	if got := r.files.Draft("s1"); got != "unsent idea" {
		t.Fatalf("draft after 1.1 s = %q", got)
	}
	r.typ("!")
	r.h.Advance(500 * time.Millisecond) // a new edit restarts the debounce
	if got := r.files.Draft("s1"); got != "unsent idea" {
		t.Fatalf("debounce did not restart: %q", got)
	}
	r.h.Advance(600 * time.Millisecond)
	if got := r.files.Draft("s1"); got != "unsent idea!" {
		t.Fatalf("second draft = %q", got)
	}
	// Leaving saves at once, the other session starts empty, and coming back restores.
	r.typ("?")
	r.h.Send(navigateTo("s2"))
	if got := r.composerText(); got != "" {
		t.Fatalf("other session shows %q", got)
	}
	if got := r.files.Draft("s1"); got != "unsent idea!?" {
		t.Fatalf("draft not saved on leaving: %q", got)
	}
	r.h.Send(navigateTo("s1"))
	if got := r.composerText(); got != "unsent idea!?" {
		t.Fatalf("draft not restored: %q", got)
	}
	r.enter() // sending clears the draft
	if got := r.files.Draft("s1"); got != "" {
		t.Fatalf("draft kept after send: %q", got)
	}
}

// Requirements 5.12, 5.18: the external editor loads the saved text, keeps
// attachment chips, and failures leave the input unchanged with a message.
func TestExternalEditor(t *testing.T) {
	env := func(k string) string {
		if k == "EDITOR" {
			return "fake-editor"
		}
		return ""
	}
	var got string
	r := newRig(t, rigOpts{route: session1(), getenv: env, editor: func(text string) (string, error) {
		got = text
		return "rewritten\n", nil
	}})
	r.typ("draft text")
	r.paste(writeTemp(t, "a.png", []byte("x")))
	r.leader('e')
	if got != "draft text" {
		t.Fatalf("editor got %q", got)
	}
	if c := r.composerText(); c != "rewritten[a.png]" {
		t.Fatalf("composer = %q", c)
	}

	noEditors(t)
	r = newRig(t, rigOpts{route: session1(), getenv: func(string) string { return "" }})
	r.typ("kept")
	r.leader('e')
	r.want("EDITOR")
	if c := r.composerText(); c != "kept" {
		t.Fatalf("composer = %q", c)
	}

	r = newRig(t, rigOpts{route: session1(), getenv: env, editor: func(string) (string, error) { return "", errors.New("exit status 1") }})
	r.typ("kept")
	r.leader('e')
	r.want("exit status 1")
	if c := r.composerText(); c != "kept" {
		t.Fatalf("composer = %q", c)
	}
}

// Requirement 1.7 and 3.x: --prompt shows in the Home composer without being sent.
func TestPromptOptionSeedsHomeComposerWithoutSending(t *testing.T) {
	r := newRig(t, rigOpts{prompt: "explain this repo"})
	r.want("explain this repo")
	if len(r.prompts()) != 0 {
		t.Fatal("prompt was sent")
	}
}

// Requirement 5.9: input that starts with ! runs the rest as a shell command.
func TestBangInputRunsAsShellCommand(t *testing.T) {
	r := newRig(t, rigOpts{route: session1()})
	r.typ("!ls -la")
	r.enter()
	sh := r.core.calls("POST", "/shell")
	if len(sh) != 1 || !strings.Contains(sh[0].Body, `"command":"ls -la"`) {
		t.Fatalf("shell calls %+v", sh)
	}
	if len(r.prompts()) != 0 {
		t.Fatal("a shell command was sent as a prompt")
	}
}

// noEditors makes the test machine look like it has no default editor.
func noEditors(t *testing.T) {
	old := term.LookPath
	term.LookPath = func(string) (string, error) { return "", errors.New("not found") }
	t.Cleanup(func() { term.LookPath = old })
}
