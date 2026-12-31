package schedule

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/codemode"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/proc"
)

// Limits of one condition check.
const (
	ShellTimeout   = time.Minute
	CodeTimeout    = 30 * time.Second
	CodeToolCalls  = 20
	MaxCheckOutput = 32 * 1024
	// MaxMessage is the most check text added to the prompt.
	MaxMessage = 4 * 1024
	// UntilEvery and UntilFor are the defaults of an until schedule with no
	// when and no end.
	UntilEvery = "30 seconds"
	UntilFor   = "24 hours"
)

// CheckResult is the outcome of one condition check.
type CheckResult struct {
	Wake bool
	// State is kept for the next check: the state a code check returned,
	// or the output of a shell check.
	State json.RawMessage
	// Message is added to the prompt when the check wakes the session.
	Message string
	// Output is shown to the user as the last check output.
	Output string
}

// Condition returns the condition of sc and whether it is an until
// condition; nil when sc has none.
func Condition(sc session.Schedule) (*session.ScheduleCondition, bool) {
	if sc.Until != nil {
		return sc.Until, true
	}
	return sc.If, false
}

// toolRef finds tools.<name> and tools["name"] in a program.
var toolRef = regexp.MustCompile(`\btools\s*(?:\.\s*([A-Za-z_$][\w$]*)|\[\s*(?:"([^"]+)"|'([^']+)')\s*\])`)

// dynamicTool finds tools[...] with anything other than a string literal.
var dynamicTool = regexp.MustCompile(`\btools\s*\[\s*[^"'\s]`)

// CodeTools lists the tools a code check names, in order of first use. A
// tool picked at run time (tools[x]) is refused, because each tool is
// approved when the schedule is made.
func CodeTools(code string) ([]string, error) {
	if dynamicTool.MatchString(code) {
		return nil, invalid("a code check must call tools by name, like tools.read(...) or tools[\"my-tool\"](...)")
	}
	var out []string
	for _, m := range toolRef.FindAllStringSubmatch(code, -1) {
		name := m[1] + m[2] + m[3]
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out, nil
}

func checkCondition(c *session.ScheduleCondition) error {
	run, code := strings.TrimSpace(c.Run) != "", strings.TrimSpace(c.Code) != ""
	if run == code {
		return invalid("a condition needs exactly one of run (a shell command) or code (a program)")
	}
	criteria := 0
	if c.Is != "" {
		criteria++
	}
	if c.Matches != "" {
		criteria++
		if _, err := regexp.Compile(c.Matches); err != nil {
			return invalid("matches is not a valid regular expression: %v", err)
		}
	}
	if c.Changes {
		criteria++
	}
	if code && criteria > 0 {
		return invalid("is, matches and changes only apply to run")
	}
	if criteria > 1 {
		return invalid("use only one of is, matches and changes")
	}
	if code {
		if _, err := CodeTools(c.Code); err != nil {
			return err
		}
	}
	return nil
}

// ShellCheck runs a shell condition in dir. prev is the output of the last
// check (for changes). Alone, exit 0 passes and any other exit is "not yet";
// with is, matches or changes, a non-zero exit is an error and exit 0 passes
// when the output fits.
func ShellCheck(ctx context.Context, dir string, c *session.ScheduleCondition, prev json.RawMessage) (CheckResult, error) {
	ctx, cancel := context.WithTimeout(ctx, ShellTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", c.Run)
	cmd.Dir = dir
	var stdout, stderr capped
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	groupKill(cmd)
	cmd.WaitDelay = time.Second
	proc.Hide(cmd)
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return CheckResult{}, fmt.Errorf("the check command ran longer than %s", ShellTimeout)
	}
	out := stdout.String()
	state, _ := json.Marshal(out)
	res := CheckResult{State: state, Output: strings.TrimSpace(out)}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return CheckResult{}, fmt.Errorf("the check command did not start: %v", err)
	}
	failed := err != nil
	plain := c.Is == "" && c.Matches == "" && !c.Changes
	if failed {
		if plain {
			return res, nil // not yet
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = res.Output
		}
		return CheckResult{}, fmt.Errorf("the check command exited with %d: %s", exit.ExitCode(), cut(msg, 500))
	}
	switch {
	case c.Is != "":
		res.Wake = strings.TrimSpace(out) == c.Is
	case c.Matches != "":
		res.Wake = regexp.MustCompile(c.Matches).MatchString(out)
	case c.Changes:
		var before *string
		if len(prev) > 0 {
			_ = json.Unmarshal(prev, &before)
		}
		res.Wake = before != nil && *before != out
	default:
		res.Wake = true
	}
	if res.Wake && res.Output != "" {
		res.Message = "The check `" + cut(c.Run, 200) + "` printed:\n" + cut(res.Output, MaxMessage)
	}
	return res, nil
}

// CodeCheck runs a code condition. The program sees state (the state of
// the last check, null at first), now (unix milliseconds) and runs (the
// number of earlier checks), and returns a boolean or {wake, state,
// message}. caller runs the tool calls; names are the tools it may call.
func CodeCheck(ctx context.Context, c *session.ScheduleCondition, state json.RawMessage, runs int, now time.Time, names []string, caller codemode.ToolCaller) (CheckResult, error) {
	if len(state) == 0 {
		state = json.RawMessage("null")
	}
	// On the first line, so the program's own line numbers stay the same.
	src := "const state = " + string(state) + ", now = " + strconv.FormatInt(now.UnixMilli(), 10) +
		", runs = " + strconv.Itoa(runs) + "; " + c.Code
	res := codemode.Run(ctx, src, names, caller, codemode.Limits{Timeout: CodeTimeout, MaxToolCalls: CodeToolCalls, MaxOutputBytes: MaxCheckOutput})
	if res.Error != nil {
		return CheckResult{}, fmt.Errorf("the check program failed: %v", res.Error)
	}
	out := CheckResult{State: state, Output: strings.Join(res.Console, "\n")}
	var b bool
	if json.Unmarshal(res.Value, &b) == nil {
		out.Wake = b
		return out, nil
	}
	var obj struct {
		Wake    *bool           `json:"wake"`
		State   json.RawMessage `json:"state"`
		Message string          `json:"message"`
	}
	if err := json.Unmarshal(res.Value, &obj); err != nil || obj.Wake == nil {
		return CheckResult{}, errors.New("the check program must return true, false or {wake, state, message}; it returned " + cut(string(res.Value), 200))
	}
	out.Wake = *obj.Wake
	if len(obj.State) > 0 {
		if len(obj.State) > MaxCheckOutput {
			return CheckResult{}, fmt.Errorf("the check state is larger than %d bytes", MaxCheckOutput)
		}
		out.State = obj.State
	}
	if out.Wake {
		out.Message = cut(obj.Message, MaxMessage)
	}
	return out, nil
}

func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// capped keeps the first MaxCheckOutput bytes written to it.
type capped struct{ buf bytes.Buffer }

func (c *capped) Write(p []byte) (int, error) {
	if room := MaxCheckOutput - c.buf.Len(); room > 0 {
		if len(p) > room {
			c.buf.Write(p[:room])
		} else {
			c.buf.Write(p)
		}
	}
	return len(p), nil
}

func (c *capped) String() string { return c.buf.String() }
