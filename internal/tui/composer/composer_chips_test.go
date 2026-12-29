package composer

import (
	"context"
	"errors"
	"github.com/dhana0123/bellu-code/internal/tui/term"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeCore struct {
	err     error
	prompts []PromptRequest
	shells  []string
	cmds    [][2]string
}

func (f *fakeCore) Prompt(_ context.Context, r PromptRequest) error {
	f.prompts = append(f.prompts, r)
	return f.err
}
func (f *fakeCore) Shell(_ context.Context, c string) error {
	f.shells = append(f.shells, c)
	return f.err
}
func (f *fakeCore) Command(_ context.Context, n, a string) error {
	f.cmds = append(f.cmds, [2]string{n, a})
	return f.err
}

func TestPasteChipExpandsExactly(t *testing.T) {
	in := NewInput()
	long := "a\nb\nc\nd\ne\nf"
	in.Insert("x ")
	in.Paste(long)
	in.Insert(" y")
	if got := in.Display(); got != "x [Pasted 6 lines] y" {
		t.Fatal(got)
	}
	if in.Expand() != "x "+long+" y" {
		t.Fatal(in.Expand())
	}
	five := NewInput()
	five.Paste("1\n2\n3\n4\n5")
	if len(five.Chips()) != 0 || five.Text() != "1\n2\n3\n4\n5" {
		t.Fatal("five lines must stay text")
	}
	// the chip is one atom
	in.BufferEnd(false)
	in.Left(false)
	in.Left(false)
	in.DeleteBackward()
	if len(in.Chips()) != 0 {
		t.Fatal("chip should delete as one atom")
	}
	in.Undo()
	if len(in.Chips()) != 1 {
		t.Fatal("undo should restore chip")
	}
}

func TestSubmitRules(t *testing.T) {
	ctx := context.Background()
	core := &fakeCore{}
	in := NewInput()
	in.Insert("  \n ")
	if o := Submit(ctx, in, core, nil); o.Action != ActionNone || in.Text() != "  \n " {
		t.Fatal("whitespace must send nothing and keep input")
	}
	in.SetText("!ls -l")
	if o := Submit(ctx, in, core, nil); o.Action != ActionShell || core.shells[0] != "ls -l" || in.Text() != "" {
		t.Fatal(o, core.shells)
	}
	in.SetText("/model  gpt 5")
	Submit(ctx, in, core, []string{"model"})
	if core.cmds[0] != [2]string{"model", "gpt 5"} {
		t.Fatal(core.cmds)
	}
	in.SetText("/unknown x")
	if o := Submit(ctx, in, core, []string{"model"}); o.Action != ActionPrompt {
		t.Fatal("unknown command is a prompt")
	}
}

func TestSubmitChipOnlyAndFailureKeepsInput(t *testing.T) {
	ctx := context.Background()
	core := &fakeCore{err: errors.New("quota exceeded")}
	in := NewInput()
	in.InsertChip(Chip{Kind: ChipAttachment, Label: "a.png", Ref: "r1"})
	in.Insert("see ")
	in.InsertChip(Chip{Kind: ChipMention, Label: "main.go", TargetKind: "file"})
	before := in.Text()
	o := Submit(ctx, in, core, nil)
	if o.Err == nil || o.Err.Error() != "quota exceeded" || in.Text() != before || len(in.Chips()) != 2 {
		t.Fatal("failure must keep input", o)
	}
	core.err = nil
	Submit(ctx, in, core, nil)
	r := core.prompts[1]
	if r.Text != "see @main.go" || len(r.Mentions) != 1 || len(r.Attachments) != 1 || in.Text() != "" {
		t.Fatalf("%+v", r)
	}
	chipOnly := NewInput()
	chipOnly.InsertChip(Chip{Kind: ChipAttachment, Label: "b"})
	if Submit(ctx, chipOnly, core, nil).Action != ActionPrompt {
		t.Fatal("chip-only should send")
	}
}

type fakeUp struct{ err error }

func (f fakeUp) Upload(_ context.Context, n, m string, _ []byte) (Attachment, error) {
	return Attachment{Name: n, Ref: "id", Mime: m}, f.err
}

func TestAttach(t *testing.T) {
	in := NewInput()
	in.Insert("hi")
	if err := Attach(context.Background(), in, fakeUp{err: errors.New("too big")}, "a.png", "image/png", nil); err == nil || len(in.Chips()) != 0 || in.Text() != "hi" {
		t.Fatal("failed upload must not add chip")
	}
	if err := Attach(context.Background(), in, fakeUp{}, "a.png", "image/png", nil); err != nil || len(in.Chips()) != 1 {
		t.Fatal("chip after success")
	}
}

func TestPopupSlashAndMention(t *testing.T) {
	var items []Item
	for i := 0; i < 80; i++ {
		items = append(items, Item{Name: "cmd" + string(rune('a'+i%26)) + strings.Repeat("x", i)})
	}
	p := NewPopup(SlashPopup)
	p.SetItems(items)
	if !p.Update("/cm", 3) {
		t.Fatal("open")
	}
	if rows, empty := p.Rows(); empty || len(rows) != PopupLimit {
		t.Fatal(len(rows))
	}
	p.Update("/zzz", 4)
	if rows, empty := p.Rows(); !empty || rows[0].Name != EmptyRowText {
		t.Fatal("empty row")
	}
	p.Update("/c", 2)
	p.Dismiss()
	if p.Update("/cm", 3) {
		t.Fatal("escape keeps closed for same trigger")
	}
	if p.Update("", 0) {
		t.Fatal("deleting trigger closes")
	}
	if !p.Update("/c", 2) {
		t.Fatal("reopens after trigger removed")
	}

	m := NewPopup(MentionPopup)
	m.SetItems([]Item{{Name: "main.go", Kind: "file"}})
	in := NewInput()
	in.Insert("see @ma")
	if !m.Update(in.Text(), in.Cursor()) || m.Query() != "ma" {
		t.Fatal(m.Query())
	}
	if !m.Accept(in) || in.Expand() != "see @main.go" || len(in.Chips()) != 1 {
		t.Fatal(in.Expand())
	}
	if m.Update("a@b", 3) {
		t.Fatal("@ inside a word is not a trigger")
	}
}

type fakeClock struct {
	mu sync.Mutex
	fs []func()
}

func (c *fakeClock) AfterFunc(d time.Duration, f func()) func() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d != MentionDebounce {
		panic("wrong debounce")
	}
	idx := len(c.fs)
	c.fs = append(c.fs, f)
	return func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		had := c.fs[idx] != nil
		c.fs[idx] = nil
		return had
	}
}
func (c *fakeClock) fire() {
	c.mu.Lock()
	fs := append([]func(){}, c.fs...)
	for i := range c.fs {
		c.fs[i] = nil
	}
	c.mu.Unlock()
	for _, f := range fs {
		if f != nil {
			f()
		}
	}
}

type fakeFinder struct {
	mu      sync.Mutex
	queries []string
}

func (f *fakeFinder) Find(_ context.Context, q string) ([]Item, error) {
	f.mu.Lock()
	f.queries = append(f.queries, q)
	f.mu.Unlock()
	return []Item{{Name: q}}, nil
}

func TestSearcherDebounce(t *testing.T) {
	clk, fnd := &fakeClock{}, &fakeFinder{}
	var got []string
	s := NewSearcher(clk, fnd, func(q string, _ []Item, _ error) { got = append(got, q) })
	s.Query("a")
	s.Query("ab")
	s.Query("abc")
	clk.fire()
	if len(fnd.queries) != 1 || fnd.queries[0] != "abc" || len(got) != 1 || got[0] != "abc" {
		t.Fatal(fnd.queries, got)
	}
	s.Query("x")
	s.Cancel()
	clk.fire()
	if len(fnd.queries) != 1 {
		t.Fatal("cancelled search must not run")
	}
}

func TestEditor(t *testing.T) {
	in := NewInput()
	in.Insert("old")
	in.InsertChip(Chip{Kind: ChipAttachment, Label: "a"})
	env := map[string]string{"EDITOR": "ed"}
	run := func(write string, err error) func(*exec.Cmd) error {
		return func(c *exec.Cmd) error {
			if err != nil {
				return err
			}
			return os.WriteFile(c.Args[len(c.Args)-1], []byte(write), 0o600)
		}
	}
	mk := func(e map[string]string, r func(*exec.Cmd) error) Editor {
		return Editor{Getenv: func(k string) string { return e[k] }, GOOS: "linux", Run: r}
	}
	noEditors(t)
	if err := mk(map[string]string{}, run("", nil)).Edit(in); !errors.Is(err, ErrNoEditor) || in.Text() == "" {
		t.Fatal("unset EDITOR")
	}
	before := in.Text()
	if err := mk(env, run("", errors.New("exit status 1"))).Edit(in); err == nil || in.Text() != before {
		t.Fatal("non-zero exit must keep input")
	}
	if err := mk(env, run("new text\n", nil)).Edit(in); err != nil || in.Expand() != "new text" || len(in.Chips()) != 1 {
		t.Fatal(err, in.Expand())
	}
}

// noEditors makes the test machine look like it has no default editor.
func noEditors(t *testing.T) {
	old := term.LookPath
	term.LookPath = func(string) (string, error) { return "", errors.New("not found") }
	t.Cleanup(func() { term.LookPath = old })
}
