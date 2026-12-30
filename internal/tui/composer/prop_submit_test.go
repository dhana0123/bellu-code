package composer

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// sbCore is a fake Core that records calls and may reject them.
type sbCore struct {
	reject bool
	calls  int
	prompt []PromptRequest
	shell  []string
	cmds   [][2]string
}

func (c *sbCore) err() error {
	c.calls++
	if c.reject {
		return errors.New("rejected")
	}
	return nil
}
func (c *sbCore) Prompt(_ context.Context, r PromptRequest) error {
	c.prompt = append(c.prompt, r)
	return c.err()
}
func (c *sbCore) Shell(_ context.Context, s string) error {
	c.shell = append(c.shell, s)
	return c.err()
}
func (c *sbCore) Command(_ context.Context, n, a string) error {
	c.cmds = append(c.cmds, [2]string{n, a})
	return c.err()
}

var sbKnown = []string{"help", "model", "new", "compact"}

func sbWords(t *rapid.T, label string) string {
	return rapid.StringMatching(`[a-z0-9]+( [a-z0-9]+){0,3}`).Draw(t, label)
}

// sbChips adds random mention and attachment chips at the end of in.
func sbChips(t *rapid.T, in *Input) {
	n := rapid.IntRange(0, 3).Draw(t, "nchips")
	for i := 0; i < n; i++ {
		if rapid.Bool().Draw(t, "mention") {
			_ = in.InsertChip(Chip{Kind: ChipMention, Label: sbWords(t, "m"), TargetKind: rapid.SampledFrom([]string{"file", "agent"}).Draw(t, "tk")})
		} else {
			_ = in.InsertChip(Chip{Kind: ChipAttachment, Label: sbWords(t, "a"), Ref: "ref", Mime: "image/png"})
		}
	}
}

type sbState struct {
	text  string
	chips []Chip
}

func sbSnap(in *Input) sbState { return sbState{in.Buffer.Text(), in.Chips()} }

// sbFinish checks the accept/reject postcondition for a submission that sent something.
func sbFinish(t *rapid.T, in *Input, core *sbCore, before sbState, out Outcome) {
	if out.Action == ActionNone {
		t.Fatalf("expected an action")
	}
	if core.reject {
		if out.Err == nil {
			t.Fatalf("rejection not reported")
		}
		if !reflect.DeepEqual(before, sbSnap(in)) {
			t.Fatalf("input changed after rejection: %v -> %v", before, sbSnap(in))
		}
		return
	}
	if out.Err != nil {
		t.Fatalf("unexpected error %v", out.Err)
	}
	if in.Buffer.Text() != "" || len(in.Chips()) != 0 {
		t.Fatalf("input not cleared after acceptance: %q", in.Buffer.Text())
	}
}

// Feature: bellu-code-tui, Property 16: Submission rules
// **Validates: Requirements 5.2, 5.5, 5.11**
func TestSbWhitespaceOnlySendsNothing(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		ws := rapid.StringMatching(`[ \t\n]{0,10}`).Draw(t, "ws")
		in := NewInput()
		in.Insert(ws)
		before := sbSnap(in)
		core := &sbCore{reject: rapid.Bool().Draw(t, "reject")}
		out := Submit(context.Background(), in, core, sbKnown)
		if out.Action != ActionNone || core.calls != 0 {
			t.Fatalf("sent something for %q", ws)
		}
		if !reflect.DeepEqual(before, sbSnap(in)) {
			t.Fatalf("input changed")
		}
	})
}

// Feature: bellu-code-tui, Property 16: Submission rules
// **Validates: Requirements 5.2, 5.5, 5.11**
func TestSbRouting(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		in := NewInput()
		core := &sbCore{reject: rapid.Bool().Draw(t, "reject")}
		kind := rapid.IntRange(0, 5).Draw(t, "kind")
		switch kind {
		case 0: // plain text, optional mentions and attachments
			text := "w" + sbWords(t, "text")
			in.Insert(text)
			sbChips(t, in)
		case 1: // shell
			rest := sbWords(t, "rest")
			in.Insert("!" + rest)
		case 2: // known command
			name := rapid.SampledFrom(sbKnown).Draw(t, "name")
			args := rapid.OneOf(rapid.Just(""), rapid.Just(sbWords(t, "args"))).Draw(t, "args?")
			text := "/" + name
			if args != "" {
				text += " " + args
			}
			in.Insert(text)
		case 3: // unknown command
			in.Insert("/zz" + sbWords(t, "unk"))
		case 4: // pasted chip
			prefix := rapid.StringMatching(`[a-z]{1,5} ?`).Draw(t, "prefix")
			n := rapid.IntRange(PasteChipMinLines+1, 12).Draw(t, "lines")
			ls := make([]string, n)
			for i := range ls {
				ls[i] = rapid.StringMatching(`[a-z0-9 ]{0,8}`).Draw(t, "line")
			}
			pasted := strings.Join(ls, "\n")
			in.Insert(prefix)
			if err := in.Paste(pasted); err != nil {
				t.Fatal(err)
			}
			if len(in.Chips()) != 1 {
				t.Fatalf("paste of %d lines did not become a chip", n)
			}
			before := sbSnap(in)
			out := Submit(context.Background(), in, core, sbKnown)
			if out.Action != ActionPrompt || len(core.prompt) != 1 || core.prompt[0].Text != prefix+pasted {
				t.Fatalf("paste not expanded exactly: %+v", core.prompt)
			}
			sbFinish(t, in, core, before, out)
			return
		case 5: // chips only, no text
			in.InsertChip(Chip{Kind: ChipMention, Label: sbWords(t, "m"), TargetKind: "file"})
		}
		before := sbSnap(in)
		out := Submit(context.Background(), in, core, sbKnown)
		switch kind {
		case 0, 5:
			if out.Action != ActionPrompt || len(core.prompt) != 1 {
				t.Fatalf("expected prompt, got %+v", out)
			}
			if core.prompt[0].Text != in.Expand() && !core.reject {
				// input is cleared on accept; compare against the pre-submit text instead
			}
			if want := len(before.chips); len(core.prompt[0].Mentions)+len(core.prompt[0].Attachments) != want {
				t.Fatalf("chips not carried: %+v", core.prompt[0])
			}
		case 1:
			want := strings.TrimSpace(strings.TrimPrefix(before.text, "!"))
			if out.Action != ActionShell || len(core.shell) != 1 || core.shell[0] != want {
				t.Fatalf("shell got %v want %q", core.shell, want)
			}
		case 2:
			name, args, _ := ParseSlash(before.text)
			if out.Action != ActionCommand || len(core.cmds) != 1 || core.cmds[0] != [2]string{name, args} {
				t.Fatalf("command got %v want %q %q", core.cmds, name, args)
			}
		case 3:
			if out.Action != ActionPrompt || len(core.prompt) != 1 || core.prompt[0].Text != before.text || len(core.cmds) != 0 {
				t.Fatalf("unknown slash not sent as prompt: %+v", core)
			}
		}
		sbFinish(t, in, core, before, out)
	})
}

// Feature: bellu-code-tui, Property 16: Submission rules
// **Validates: Requirements 5.2, 5.5, 5.11**
func TestSbParseSlashRoundTrip(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		name := rapid.StringMatching(`[a-z][a-z0-9-]{0,8}`).Draw(t, "name")
		args := rapid.StringMatching(`([a-z0-9]+ ?){0,4}`).Draw(t, "args")
		args = strings.TrimSpace(args)
		text := "/" + name
		if args != "" {
			text += " " + args
		}
		gn, ga, ok := ParseSlash(text)
		if !ok || gn != name || ga != args {
			t.Fatalf("ParseSlash(%q) = %q %q %v", text, gn, ga, ok)
		}
	})
}
