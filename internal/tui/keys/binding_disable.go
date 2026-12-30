package keys

import (
	"errors"
	"fmt"
	"strings"
)

// ReleaseEventError reports a binding whose event is `release`. A terminal
// reports key presses only, so the entry is ignored and the default stays
// (Requirement 21.97).
type ReleaseEventError struct{ Key string }

func (e *ReleaseEventError) Error() string {
	return fmt.Sprintf("binding %q uses the release event, which the terminal protocol does not support; ignored, the default stays", e.Key)
}

// ParseBinding reads one binding value of the TUI configuration and returns the
// key sequence strings it binds.
//
// A string is one sequence. A list holds strings and objects. The string
// "none", the boolean false and the empty list unbind the action: the result
// is a non-nil empty slice and there is no error (Requirement 21.96). Inside a
// list, "none" and false drop that one entry. An object {key, event} is the
// string key when event is absent or "press" (Requirement 21.97); a release
// event returns a *ReleaseEventError, together with the sequences of the other
// entries of a list. Any other shape is an error.
func ParseBinding(v any) ([]string, error) {
	switch t := v.(type) {
	case nil:
		return nil, errors.New("expected a binding, got nothing")
	case bool:
		if !t {
			return []string{}, nil
		}
		return nil, errors.New("true is not a binding; use false to unbind")
	case string:
		return parseBindingString(t)
	case []string:
		out := make([]any, len(t))
		for i, s := range t {
			out[i] = s
		}
		return parseBindingList(out)
	case []any:
		return parseBindingList(t)
	case map[string]any:
		return parseBindingObject(t)
	}
	return nil, fmt.Errorf("expected a string, a list or an object, got %T", v)
}

func parseBindingString(s string) ([]string, error) {
	switch strings.TrimSpace(s) {
	case "":
		return nil, errors.New("empty key sequence")
	case "none":
		return []string{}, nil
	}
	return []string{s}, nil
}

func parseBindingObject(m map[string]any) ([]string, error) {
	key, ok := m["key"].(string)
	if !ok || strings.TrimSpace(key) == "" {
		return nil, errors.New("a binding object needs a string field key")
	}
	switch ev, _ := m["event"].(string); ev {
	case "", "press":
	case "release":
		return nil, &ReleaseEventError{Key: key}
	default:
		return nil, fmt.Errorf("event %q is not press or release", ev)
	}
	return parseBindingString(key)
}

func parseBindingList(list []any) ([]string, error) {
	out := []string{}
	var release error
	for _, e := range list {
		var seqs []string
		var err error
		switch t := e.(type) {
		case string, map[string]any:
			seqs, err = ParseBinding(t)
		case bool:
			if t {
				return nil, errors.New("true is not a binding")
			}
		default:
			return nil, fmt.Errorf("a list entry must be a string or an object, got %T", e)
		}
		var re *ReleaseEventError
		if errors.As(err, &re) {
			if release == nil {
				release = err
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, seqs...)
	}
	return out, release
}
