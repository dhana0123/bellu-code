package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/dhana0123/bellu-code/internal/core/session"
)

// ScheduleName is the tool name the model calls.
const ScheduleName = "schedule"

// ScheduleHost runs the schedule tool's actions for a session; the HTTP
// core implements it, so the tool and the routes share one code path.
type ScheduleHost interface {
	CreateSchedule(ctx context.Context, sessionID string, in session.Schedule) (session.Schedule, error)
	ListSchedules(ctx context.Context, sessionID string) ([]session.Schedule, error)
	// SetScheduleActive pauses (false) or resumes (true) a schedule of the session.
	SetScheduleActive(ctx context.Context, sessionID, id string, active bool) (session.Schedule, error)
	DeleteSchedule(ctx context.Context, sessionID, id string) error
}

// Schedule lets the agent send itself a prompt later.
type Schedule struct{ host ScheduleHost }

var _ Offerer = (*Schedule)(nil)

// NewSchedule builds the schedule tool on a host; nil keeps it off.
func NewSchedule(h ScheduleHost) *Schedule { return &Schedule{host: h} }

func (*Schedule) Name() string { return ScheduleName }

// Offered reports whether schedules are available on this server.
func (s *Schedule) Offered() bool { return s.host != nil }

func (*Schedule) Description() string {
	return "Send this session a prompt later, so work continues without the user.\n" +
		"- create: needs `prompt` and one `when`: {\"in\": \"20 minutes\"}, {\"at\": \"2026-10-27T09:00\"}, {\"every\": \"1 hour\"} " +
		"or {\"cron\": \"0 9 * * 1-5\"}, with an optional `tz` (IANA zone). Repeating schedules may stop with `ends`: " +
		"{\"after\": \"8 hours\"}, {\"at\": \"...\"} or {\"times\": 3}.\n" +
		"- Conditions run before firing, with no model call. `if` is checked on each slot and fires when it passes; `until` polls " +
		"(default every 30 seconds for 24 hours) and fires once when it passes. A condition is {\"run\": \"shell command\"} " +
		"(exit 0 passes; add `is`, `matches` or `changes: true` to test its output) or {\"code\": \"program\"}: a codemode " +
		"program with globals `state` (null at first), `now` and `runs` that returns true/false or {wake, state, message}; " +
		"it calls tools by name (tools.read(...)), and each of them is approved now so it can run unattended. " +
		"The check output or message is added to the prompt.\n" +
		"- list: shows this session's schedules.\n" +
		"- pause, resume, delete: change the schedule with `id`.\n" +
		"The prompt arrives as a new message when the session is idle, or after the running turn. " +
		"Use it when the user asks to check back, poll or repeat something later."
}

func (*Schedule) InputSchema() *jsonschema.Schema {
	str := func(d string) *jsonschema.Schema { return &jsonschema.Schema{Type: "string", Description: d} }
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"action": {Type: "string", Enum: []any{"create", "list", "pause", "resume", "delete"}, Description: "What to do"},
			"name":   str("Short label (create)"),
			"prompt": str("The message the session receives when the schedule fires (create)"),
			"when": {Type: "object", Description: "When it fires: exactly one of in, at, every, cron (create)", Properties: map[string]*jsonschema.Schema{
				"in": str("Delay, like \"20 minutes\""), "at": str("Time, like 2026-10-27T09:00"),
				"every": str("Interval, at least 30 seconds"), "cron": str("Five-field cron expression"),
				"tz": str("IANA time zone"),
			}},
			"ends": {Type: "object", Description: "When a repeating schedule stops (create)", Properties: map[string]*jsonschema.Schema{
				"after": str("Duration"), "at": str("Time"), "times": {Type: "integer", Description: "Number of runs"},
			}},
			"if":    condSchema("Checked on each slot; fire when it passes (create)"),
			"until": condSchema("Polled; fire once when it passes (create)"),
			"id":    str("Schedule id (pause, resume, delete)"),
		},
		Required: []string{"action"},
	}
}

type scheduleInput struct {
	Action string                     `json:"action"`
	Name   string                     `json:"name"`
	Prompt string                     `json:"prompt"`
	When   session.ScheduleWhen       `json:"when"`
	Ends   *session.ScheduleEnds      `json:"ends"`
	If     *session.ScheduleCondition `json:"if"`
	Until  *session.ScheduleCondition `json:"until"`
	ID     string                     `json:"id"`
}

func condSchema(desc string) *jsonschema.Schema {
	str := func(d string) *jsonschema.Schema { return &jsonschema.Schema{Type: "string", Description: d} }
	return &jsonschema.Schema{Type: "object", Description: desc, Properties: map[string]*jsonschema.Schema{
		"run": str("Shell command, run in the session folder"), "is": str("Pass when the output equals this"),
		"matches": str("Pass when the output matches this regular expression"),
		"changes": {Type: "boolean", Description: "Pass when the output differs from the last check"},
		"code":    str("Codemode program returning a boolean or {wake, state, message}"),
	}}
}

// Target is the action, so allow-always saves "create", "delete" and so on.
func (*Schedule) Target(input json.RawMessage) (Target, error) {
	var in scheduleInput
	if err := json.Unmarshal(input, &in); err != nil {
		return Target{}, err
	}
	return Target{Kind: TargetName, Value: in.Action}, nil
}

// DescribeSchedule is one line about a schedule for the model and the UI.
func DescribeSchedule(sc session.Schedule) string {
	var when string
	switch w := sc.When; {
	case w.In != "":
		when = "in " + w.In
	case w.At != "":
		when = "at " + w.At
	case w.Every != "":
		when = "every " + w.Every
	default:
		when = "cron " + w.Cron
	}
	if sc.When.TZ != "" {
		when += " (" + sc.When.TZ + ")"
	}
	if c := sc.Until; c != nil {
		when += ", until " + describeCond(c)
	} else if c := sc.If; c != nil {
		when += ", if " + describeCond(c)
	}
	line := fmt.Sprintf("%s [%s] %s", sc.ID, sc.Status, when)
	if sc.Name != "" {
		line += " " + sc.Name
	}
	if sc.NextDue != nil {
		line += ", next " + time.UnixMilli(*sc.NextDue).UTC().Format(time.RFC3339)
	}
	return line + fmt.Sprintf(", ran %d times", sc.RunCount)
}

func (s *Schedule) Run(ctx context.Context, call Call) (Result, error) {
	var in scheduleInput
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return Result{}, err
	}
	if s.host == nil {
		return ErrorResult("schedules are not available on this server"), nil
	}
	switch in.Action {
	case "create":
		sc, err := s.host.CreateSchedule(ctx, call.SessionID, session.Schedule{Name: in.Name, Prompt: in.Prompt, When: in.When, Ends: in.Ends, If: in.If, Until: in.Until})
		if err != nil {
			return ErrorResult("could not create the schedule: %v", err), nil
		}
		return Result{Text: "Created " + DescribeSchedule(sc), Metadata: map[string]any{"schedule_id": sc.ID}}, nil
	case "list":
		list, err := s.host.ListSchedules(ctx, call.SessionID)
		if err != nil {
			return ErrorResult("could not list schedules: %v", err), nil
		}
		if len(list) == 0 {
			return Result{Text: "This session has no schedules."}, nil
		}
		lines := make([]string, len(list))
		for i, sc := range list {
			lines[i] = DescribeSchedule(sc)
		}
		return Result{Text: strings.Join(lines, "\n")}, nil
	case "pause", "resume":
		if in.ID == "" {
			return ErrorResult("%s needs an id", in.Action), nil
		}
		sc, err := s.host.SetScheduleActive(ctx, call.SessionID, in.ID, in.Action == "resume")
		if err != nil {
			return ErrorResult("could not %s the schedule: %v", in.Action, err), nil
		}
		return Result{Text: DescribeSchedule(sc)}, nil
	case "delete":
		if in.ID == "" {
			return ErrorResult("delete needs an id"), nil
		}
		if err := s.host.DeleteSchedule(ctx, call.SessionID, in.ID); err != nil {
			return ErrorResult("could not delete the schedule: %v", err), nil
		}
		return Result{Text: "Deleted schedule " + in.ID + "."}, nil
	}
	return ErrorResult("unknown action %q", in.Action), nil
}

func describeCond(c *session.ScheduleCondition) string {
	if c.Run != "" {
		return "`" + c.Run + "` passes"
	}
	return "the code check passes"
}
