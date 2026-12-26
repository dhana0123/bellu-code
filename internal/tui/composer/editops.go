package composer

// EditOp is a keyable editing operation on the Composer input.
type EditOp int

const (
	OpNone EditOp = iota
	OpUndo
	OpRedo
	OpSelectAll
	OpSelectLeft
	OpSelectRight
	OpSelectWordLeft
	OpSelectWordRight
	OpSelectLineStart
	OpSelectLineEnd
	OpBufferStart
	OpBufferEnd
	OpDeleteWordForward
	OpKillToLineStart
)

var editOpNames = map[EditOp]string{
	OpUndo:              "input.undo",
	OpRedo:              "input.redo",
	OpSelectAll:         "input.select.all",
	OpSelectLeft:        "input.select.left",
	OpSelectRight:       "input.select.right",
	OpSelectWordLeft:    "input.select.word.left",
	OpSelectWordRight:   "input.select.word.right",
	OpSelectLineStart:   "input.select.line.start",
	OpSelectLineEnd:     "input.select.line.end",
	OpBufferStart:       "input.buffer.start",
	OpBufferEnd:         "input.buffer.end",
	OpDeleteWordForward: "input.delete.word.forward",
	OpKillToLineStart:   "input.kill.line.start",
}

// String returns the stable name of the operation, or "" for OpNone.
func (o EditOp) String() string { return editOpNames[o] }

// DefaultEditKeys maps key names (as the keys package spells them) to the
// operations above. Views look the pressed key up here after their own
// bindings.
var DefaultEditKeys = map[string]EditOp{
	"ctrl+z":           OpUndo,
	"ctrl+shift+z":     OpRedo,
	"ctrl+y":           OpRedo,
	"ctrl+a":           OpSelectAll,
	"shift+left":       OpSelectLeft,
	"shift+right":      OpSelectRight,
	"ctrl+shift+left":  OpSelectWordLeft,
	"ctrl+shift+right": OpSelectWordRight,
	"shift+home":       OpSelectLineStart,
	"shift+end":        OpSelectLineEnd,
	"ctrl+home":        OpBufferStart,
	"ctrl+end":         OpBufferEnd,
	"alt+d":            OpDeleteWordForward,
	"ctrl+delete":      OpDeleteWordForward,
	"alt+u":            OpKillToLineStart,
}

// ctrl+u is not an edit key: the keys package binds it to half-page-up in the
// Session_View, so kill-to-line-start uses alt+u everywhere.
//
// ctrl+y is redo. The Session_View and Home views used to bind it to yank; they
// now bind yank to alt+y, so ctrl+y means redo wherever the Composer is shown.

// actionOps maps the keys package action ids (composer.*) to operations. The
// ids are spelled out here because keys must not be imported by composer.
var actionOps = map[string]EditOp{
	"composer.redo":                OpRedo,
	"composer.select_all":          OpSelectAll,
	"composer.select_left":         OpSelectLeft,
	"composer.select_right":        OpSelectRight,
	"composer.select_word_left":    OpSelectWordLeft,
	"composer.select_word_right":   OpSelectWordRight,
	"composer.select_line_start":   OpSelectLineStart,
	"composer.select_line_end":     OpSelectLineEnd,
	"composer.buffer_start":        OpBufferStart,
	"composer.buffer_end":          OpBufferEnd,
	"composer.delete_word_forward": OpDeleteWordForward,
	"composer.kill_to_line_start":  OpKillToLineStart,
}

// OpForAction returns the operation of a keys action id such as
// "composer.redo", or OpNone when the id is not a Composer edit action.
func OpForAction(action string) EditOp { return actionOps[action] }

// Apply runs op on the input and reports whether the text, cursor or
// selection changed state in a way the caller should redraw for.
func (op EditOp) Apply(b *Buffer) bool {
	switch op {
	case OpUndo:
		return b.Undo()
	case OpRedo:
		return b.Redo()
	case OpSelectAll:
		b.SelectAll()
	case OpSelectLeft:
		b.Left(true)
	case OpSelectRight:
		b.Right(true)
	case OpSelectWordLeft:
		b.WordLeft(true)
	case OpSelectWordRight:
		b.WordRight(true)
	case OpSelectLineStart:
		b.LineStart(true)
	case OpSelectLineEnd:
		b.LineEnd(true)
	case OpBufferStart:
		b.BufferStart(false)
	case OpBufferEnd:
		b.BufferEnd(false)
	case OpDeleteWordForward:
		return b.KillWordForward()
	case OpKillToLineStart:
		return b.KillToLineStart()
	default:
		return false
	}
	return true
}

// ApplyKey looks key up in DefaultEditKeys and applies the operation. It
// reports whether the key was an edit key.
func ApplyKey(b *Buffer, key string) bool {
	op, ok := DefaultEditKeys[key]
	if !ok {
		return false
	}
	op.Apply(b)
	return true
}
