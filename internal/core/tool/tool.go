// Package tool defines the contract between the agent loop and the tools a
// model can call, plus the path rules file tools share.
package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"
)

// TargetKind says what a Target value holds.
type TargetKind string

const (
	TargetNone    TargetKind = ""
	TargetPath    TargetKind = "path"
	TargetCommand TargetKind = "command"
	TargetURL     TargetKind = "url"
	TargetName    TargetKind = "name"
)

// Target is what a call acts on, used for permission matching. The zero
// value means the tool has no target (todo, skill).
type Target struct {
	Kind  TargetKind
	Value string
	// Outside reports that a path target lies outside the project root and
	// outside paths.allowed. The permission manager must ask in that case,
	// even under an allow rule.
	Outside bool
}

// Call is one tool invocation requested by the model.
type Call struct {
	ID        string
	SessionID string
	Input     json.RawMessage
	// Progress, when set, publishes metadata while the call runs (e.g. the
	// child session id of a subagent before it finishes). It may be nil.
	Progress func(meta map[string]any)
}

// Result is what goes back to the model. When IsError is set, Text holds the
// error text and the turn continues.
type Result struct {
	Text     string
	IsError  bool
	Metadata map[string]any
}

// ErrDeclined is returned by a tool whose call the user turned down without
// a message (a dismissed question), and by Invoke for such a call. The agent
// loop treats it like a permission reject without feedback: the turn ends
// after the step's other calls settle.
var ErrDeclined = errors.New("rejected by user")

// ErrorResult builds an error Result.
func ErrorResult(format string, args ...any) Result {
	return Result{Text: fmt.Sprintf(format, args...), IsError: true}
}

// Tool is a capability the model can call.
type Tool interface {
	Name() string
	Description() string
	InputSchema() *jsonschema.Schema
	// Target extracts the path, command or URL a call acts on.
	Target(input json.RawMessage) (Target, error)
	Run(ctx context.Context, call Call) (Result, error)
}

// PermissionKeyer is a tool whose calls are checked under a permission key
// other than its name. Tools without it are checked under their name.
type PermissionKeyer interface {
	PermissionKey() string
}

// Rooted is a tool whose file paths resolve against a folder. WithPaths
// returns a copy that works in another folder, for a session switched to a
// git worktree.
type Rooted interface {
	WithPaths(p *Paths) Tool
}

// Offerer is a tool that is offered to the model only some of the time.
// Tools without it are always offered.
type Offerer interface {
	Offered() bool
}

// PermissionKey returns the key the calls of t are checked under.
func PermissionKey(t Tool) string {
	if k, ok := t.(PermissionKeyer); ok {
		if key := k.PermissionKey(); key != "" {
			return key
		}
	}
	return t.Name()
}

var (
	resolvedMu    sync.Mutex
	resolvedCache = map[*jsonschema.Schema]*jsonschema.Resolved{}
)

func resolve(s *jsonschema.Schema) (*jsonschema.Resolved, error) {
	resolvedMu.Lock()
	defer resolvedMu.Unlock()
	if r, ok := resolvedCache[s]; ok {
		return r, nil
	}
	r, err := s.Resolve(nil)
	if err != nil {
		return nil, err
	}
	resolvedCache[s] = r
	return r, nil
}

// ValidateInput checks input against the tool's schema.
func ValidateInput(t Tool, input json.RawMessage) error {
	s := t.InputSchema()
	if s == nil {
		return nil
	}
	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}
	var v any
	if err := json.Unmarshal(input, &v); err != nil {
		return fmt.Errorf("arguments are not valid JSON: %w", err)
	}
	r, err := resolve(s)
	if err != nil {
		return fmt.Errorf("tool %s has an invalid input schema: %w", t.Name(), err)
	}
	if err := r.Validate(v); err != nil {
		return err
	}
	return nil
}

// Invoke validates the call input and runs the tool. Invalid arguments and
// run errors become error results so the agent loop can hand them to the
// model; only context cancellation is returned as an error.
func Invoke(ctx context.Context, t Tool, call Call) (Result, error) {
	if err := ValidateInput(t, call.Input); err != nil {
		return ErrorResult("invalid arguments for %s: %v", t.Name(), err), nil
	}
	res, err := t.Run(ctx, call)
	if err != nil {
		if errors.Is(err, ErrDeclined) {
			return Result{Metadata: res.Metadata}, ErrDeclined
		}
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		return ErrorResult("%v", err), nil
	}
	return res, nil
}
