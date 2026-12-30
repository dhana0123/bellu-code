package composer

import (
	"errors"
	"fmt"
	"strings"
)

// PasteChipMinLines is the line count above which pasted text collapses into a chip.
const PasteChipMinLines = 5

// ChipKind identifies what a chip stands for.
type ChipKind int

const (
	ChipMention ChipKind = iota
	ChipAttachment
	ChipPaste
)

// Chip is an atomic element of the input. It occupies exactly one grapheme in the
// buffer, so cursor motion, deletion and undo treat it as a unit.
type Chip struct {
	Kind ChipKind
	// Label is the mention name, the attachment file name, or empty for a paste.
	Label string
	// TargetKind is "file" or "agent" for mentions.
	TargetKind string
	// Text is the full pasted text of a paste chip.
	Text string
	// Lines is the line count of a paste chip.
	Lines int
	// Ref is the Core reference of an uploaded attachment (id or URL).
	Ref string
	// Mime is the media type of an uploaded attachment.
	Mime string
	// Pending marks an attachment that is not uploaded yet (Home_View). It has
	// no Ref; PendingID names it and Path or the blob of PendingID holds the bytes.
	Pending bool
	// PendingID identifies a pending attachment.
	PendingID string
	// Path is the file of a pending attachment, empty for clipboard data.
	Path string
}

// Display is the short text drawn for the chip.
func (c Chip) Display() string {
	switch c.Kind {
	case ChipMention:
		return "@" + c.Label
	case ChipAttachment:
		if c.Pending {
			return "[" + c.Label + " · " + PendingMark + "]"
		}
		return "[" + c.Label + "]"
	default:
		return fmt.Sprintf("[Pasted %d lines]", c.Lines)
	}
}

// ErrTooManyChips is returned when the chip table is full.
var ErrTooManyChips = errors.New("too many chips in one prompt")

const (
	chipBase = 0xE000 // private use area; one rune per chip
	chipMax  = 0xF8FF
)

func isChipRune(r rune) bool { return r >= chipBase && r <= chipMax }

// Input is a Buffer whose text may contain chips. Chips are stored as one private-use
// rune each, so every Buffer edit, undo and redo keeps them atomic.
type Input struct {
	*Buffer
	chips map[rune]Chip
	next  rune
}

// NewInput returns an empty input.
func NewInput() *Input {
	return &Input{Buffer: NewBuffer(), chips: map[rune]Chip{}, next: chipBase}
}

// InputOver wraps an existing Buffer as an Input without chips. It lets code
// that only holds a Buffer use the Input methods; edits go to the Buffer.
func InputOver(b *Buffer) *Input {
	return &Input{Buffer: b, chips: map[rune]Chip{}, next: chipBase}
}

func stripChipRunes(s string) string {
	return strings.Map(func(r rune) rune {
		if isChipRune(r) {
			return -1
		}
		return r
	}, s)
}

// Insert inserts typed text. Characters reserved for chips are dropped.
func (in *Input) Insert(text string) bool { return in.Buffer.Insert(stripChipRunes(text)) }

// SetText replaces the whole content with plain text and forgets all chips.
func (in *Input) SetText(s string) {
	in.Buffer.SetText(stripChipRunes(s))
	in.chips = map[rune]Chip{}
	in.next = chipBase
}

// InsertChip inserts c at the cursor as one atom.
func (in *Input) InsertChip(c Chip) error {
	if in.next > chipMax {
		return ErrTooManyChips
	}
	r := in.next
	if !in.Buffer.insert(string(r), kindOther) {
		return nil // buffer full: nothing inserted, no chip registered
	}
	in.chips[r] = c
	in.next++
	return nil
}

// Paste inserts pasted text. Text over PasteChipMinLines lines becomes one paste chip.
func (in *Input) Paste(text string) error {
	text = normalize(stripChipRunes(text))
	if text == "" {
		return nil
	}
	lines := strings.Count(text, "\n") + 1
	if lines > PasteChipMinLines && CurrentOptions().PasteSummary {
		return in.InsertChip(Chip{Kind: ChipPaste, Text: text, Lines: lines})
	}
	in.Buffer.insert(text, kindOther)
	return nil
}

// segments walks the text, calling text for runs and chip for atoms in order.
func (in *Input) walk(text func(string), chip func(Chip)) {
	var run strings.Builder
	for _, g := range split(in.Buffer.Text()) {
		if rs := []rune(g); len(rs) == 1 && isChipRune(rs[0]) {
			if c, ok := in.chips[rs[0]]; ok {
				if run.Len() > 0 {
					text(run.String())
					run.Reset()
				}
				chip(c)
				continue
			}
		}
		run.WriteString(g)
	}
	if run.Len() > 0 {
		text(run.String())
	}
}

// Chips returns the chips present in the current text, in order.
func (in *Input) Chips() []Chip {
	var out []Chip
	in.walk(func(string) {}, func(c Chip) { out = append(out, c) })
	return out
}

// Expand returns the text a prompt carries: paste chips become their full text,
// mention chips become @name and attachment chips contribute nothing.
func (in *Input) Expand() string {
	var sb strings.Builder
	in.walk(func(s string) { sb.WriteString(s) }, func(c Chip) {
		switch c.Kind {
		case ChipPaste:
			sb.WriteString(c.Text)
		case ChipMention:
			sb.WriteString("@" + c.Label)
		}
	})
	return sb.String()
}

// Display returns the text as drawn, with chips shown by their short form.
func (in *Input) Display() string {
	var sb strings.Builder
	in.walk(func(s string) { sb.WriteString(s) }, func(c Chip) { sb.WriteString(c.Display()) })
	return sb.String()
}

// replaceRange swaps graphemes [s,e) for one chip or text as a single undo step.
func (in *Input) replaceRange(s, e int, ins string, chip *Chip) error {
	if s < 0 || e < s || e > in.Buffer.GraphemeLen() {
		return nil
	}
	if chip != nil {
		if in.next > chipMax {
			return ErrTooManyChips
		}
		r := in.next
		in.next++
		in.chips[r] = *chip
		ins = string(r)
	}
	in.Buffer.record(kindOther)
	in.Buffer.replace(s, e, split(ins))
	in.Buffer.killPending = false
	return nil
}

// DisplayCursor returns the cursor line and column (zero-based) in the text of
// Display, where a chip is as wide as its short form. Columns count runes.
func (in *Input) DisplayCursor() (line, col int) {
	gs := split(in.Buffer.Text())
	cur := min(in.Buffer.Cursor(), len(gs))
	for _, g := range gs[:cur] {
		rs := []rune(g)
		switch {
		case g == "\n":
			line++
			col = 0
		case len(rs) == 1 && isChipRune(rs[0]):
			if c, ok := in.chips[rs[0]]; ok {
				col += len([]rune(c.Display()))
			} else {
				col++
			}
		default:
			col++
		}
	}
	return line, col
}
