package keys

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Chord is one key press with modifiers.
type Chord struct {
	Key   string // canonical key name, or a single rune
	Ctrl  bool
	Alt   bool
	Shift bool
	Super bool
}

// KeySeq is one chord, the leader key followed by one chord, or a sequence
// of two to MaxSeqLen chords (Chord followed by Tail). Tail is empty for a
// leader sequence. Compare sequences with Equal, not ==.
type KeySeq struct {
	Leader bool
	Chord  Chord
	Tail   []Chord
}

const leaderPrefix = "<leader>"

var namedKeys = map[string]string{
	"enter": "enter", "return": "enter", "esc": "esc", "escape": "esc",
	"tab": "tab", "space": "space", "backspace": "backspace", "delete": "delete",
	"insert": "insert", "up": "up", "down": "down", "left": "left", "right": "right",
	"home": "home", "end": "end", "pgup": "pgup", "pageup": "pgup",
	"pgdn": "pgdn", "pagedown": "pgdn", "pgdown": "pgdn",
}

func init() {
	for i := 1; i <= 12; i++ {
		k := fmt.Sprintf("f%d", i)
		namedKeys[k] = k
	}
}

// ParseChord parses text such as "ctrl+x", "alt+b", "shift+tab", "esc",
// "pgup", "super+k" or "f5". A single upper-case letter without modifiers is kept as
// written ("M"), which stands for shift plus that letter.
func ParseChord(s string) (Chord, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Chord{}, fmt.Errorf("empty key")
	}
	var c Chord
	parts := strings.Split(s, "+")
	// A trailing "+" key ("ctrl++") yields an empty last part.
	if len(parts) > 1 && parts[len(parts)-1] == "" && parts[len(parts)-2] == "" {
		parts = append(parts[:len(parts)-2], "+")
	}
	for _, m := range parts[:len(parts)-1] {
		switch strings.ToLower(m) {
		case "ctrl":
			if c.Ctrl {
				return Chord{}, fmt.Errorf("duplicate modifier %q", m)
			}
			c.Ctrl = true
		case "alt":
			if c.Alt {
				return Chord{}, fmt.Errorf("duplicate modifier %q", m)
			}
			c.Alt = true
		case "shift":
			if c.Shift {
				return Chord{}, fmt.Errorf("duplicate modifier %q", m)
			}
			c.Shift = true
		case "super", "cmd", "meta", "win":
			if c.Super {
				return Chord{}, fmt.Errorf("duplicate modifier %q", m)
			}
			c.Super = true
		default:
			return Chord{}, fmt.Errorf("unknown modifier %q", m)
		}
	}
	key := parts[len(parts)-1]
	if name, ok := namedKeys[strings.ToLower(key)]; ok {
		c.Key = name
	} else if utf8.RuneCountInString(key) == 1 {
		r, _ := utf8.DecodeRuneInString(key)
		if !unicode.IsPrint(r) || unicode.IsSpace(r) {
			return Chord{}, fmt.Errorf("unsupported key %q", key)
		}
		if unicode.IsUpper(r) && !c.Ctrl && !c.Alt && !c.Shift && !c.Super {
			c.Key = key
		} else if unicode.IsUpper(r) {
			c.Key = string(unicode.ToLower(r))
			c.Shift = true
		} else {
			c.Key = key
		}
	} else {
		return Chord{}, fmt.Errorf("unknown key %q", key)
	}
	return c, nil
}

// ParseSeq parses a chord, "<leader>" followed by a chord, or two to
// MaxSeqLen chords separated by spaces ("g g").
func ParseSeq(s string) (KeySeq, error) {
	t := strings.TrimSpace(s)
	if strings.HasPrefix(strings.ToLower(t), leaderPrefix) {
		rest := strings.TrimSpace(t[len(leaderPrefix):])
		if len(strings.Fields(rest)) > 1 {
			return KeySeq{}, fmt.Errorf("a leader sequence is the leader and one chord")
		}
		c, err := ParseChord(rest)
		if err != nil {
			return KeySeq{}, err
		}
		return KeySeq{Leader: true, Chord: c}, nil
	}
	parts := strings.Fields(t)
	if len(parts) == 0 {
		return KeySeq{}, fmt.Errorf("empty key")
	}
	return ParseSeqList(parts)
}

// String returns the canonical text; ParseSeq(q.String()) equals q.
func (c Chord) String() string {
	var b strings.Builder
	if c.Ctrl {
		b.WriteString("ctrl+")
	}
	if c.Super {
		b.WriteString("super+")
	}
	if c.Alt {
		b.WriteString("alt+")
	}
	if c.Shift {
		b.WriteString("shift+")
	}
	if c.Key == "enter" {
		b.WriteString("return") // the reference spelling (Requirement 1.16); ParseChord reads both
	} else {
		b.WriteString(c.Key)
	}
	return b.String()
}

func (q KeySeq) String() string {
	if q.Leader {
		return leaderPrefix + q.Chord.String()
	}
	if len(q.Tail) == 0 {
		return q.Chord.String()
	}
	parts := make([]string, 0, 1+len(q.Tail))
	parts = append(parts, q.Chord.String())
	for _, c := range q.Tail {
		parts = append(parts, c.String())
	}
	return strings.Join(parts, " ")
}
