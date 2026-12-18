// Package schedule decides when schedules fire and fires them. A schedule
// sends a prompt to its session once after a delay, at a time, every
// interval or on a cron expression; the records live in the session store.
package schedule

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/session"
)

// Limits of a schedule.
const (
	// MinEvery is the shortest interval of an every schedule.
	MinEvery = 30 * time.Second
	// MaxPrompt is the longest prompt, in bytes.
	MaxPrompt = 32 * 1024
	// MaxName is the longest name, in characters.
	MaxName = 120
	// MaxPerSession is the most schedules one session may have that are not done.
	MaxPerSession = 50
)

// ErrInvalid wraps every validation failure.
var ErrInvalid = errors.New("schedule: invalid")

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

var durationUnits = map[string]time.Duration{
	"s": time.Second, "sec": time.Second, "secs": time.Second, "second": time.Second, "seconds": time.Second,
	"m": time.Minute, "min": time.Minute, "mins": time.Minute, "minute": time.Minute, "minutes": time.Minute,
	"h": time.Hour, "hr": time.Hour, "hrs": time.Hour, "hour": time.Hour, "hours": time.Hour,
	"d": 24 * time.Hour, "day": 24 * time.Hour, "days": 24 * time.Hour,
	"w": 7 * 24 * time.Hour, "week": 7 * 24 * time.Hour, "weeks": 7 * 24 * time.Hour,
}

// ParseDuration reads a positive duration: Go syntax ("90s", "1h30m") or
// a count and a unit ("5 minutes", "2 hours", "1 day").
func ParseDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if d, err := time.ParseDuration(s); err == nil {
		if d <= 0 {
			return 0, invalid("duration %q must be positive", s)
		}
		return d, nil
	}
	f := strings.Fields(strings.ToLower(s))
	if len(f) == 1 {
		// "5m" style without a space, with day and week units.
		i := strings.IndexFunc(f[0], func(r rune) bool { return (r < '0' || r > '9') && r != '.' })
		if i > 0 {
			f = []string{f[0][:i], f[0][i:]}
		}
	}
	if len(f) != 2 {
		return 0, invalid("duration %q: use a count and a unit, like \"5 minutes\"", s)
	}
	n, err := strconv.ParseFloat(f[0], 64)
	unit, ok := durationUnits[f[1]]
	if err != nil || !ok || n <= 0 {
		return 0, invalid("duration %q: use a count and a unit, like \"5 minutes\"", s)
	}
	return time.Duration(n * float64(unit)), nil
}

// Location returns the time zone of name; "" is the server's local zone.
func Location(name string) (*time.Location, error) {
	if name == "" {
		return time.Local, nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, invalid("unknown time zone %q", name)
	}
	return loc, nil
}

// ParseAt reads a time: RFC 3339 with an offset, or a wall-clock time
// ("2026-10-27T09:00", "2026-10-27 09:00:00") in loc.
func ParseAt(s string, loc *time.Location) (time.Time, error) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t, nil
		}
	}
	return time.Time{}, invalid("time %q: use 2006-01-02T15:04 or RFC 3339", s)
}

// kind returns which field of w is set, or an error unless exactly one is.
func kind(w session.ScheduleWhen) (string, error) {
	var set []string
	for k, v := range map[string]string{"in": w.In, "at": w.At, "every": w.Every, "cron": w.Cron} {
		if strings.TrimSpace(v) != "" {
			set = append(set, k)
		}
	}
	if len(set) != 1 {
		return "", invalid("when needs exactly one of in, at, every or cron")
	}
	return set[0], nil
}

// Repeats reports whether w fires more than once.
func Repeats(w session.ScheduleWhen) bool {
	k, _ := kind(w)
	return k == "every" || k == "cron"
}

// Plan validates in and returns a new active schedule whose first run is
// computed from now. The caller sets ID and SessionID.
func Plan(in session.Schedule, now time.Time) (session.Schedule, error) {
	in.Name = strings.TrimSpace(in.Name)
	if len([]rune(in.Name)) > MaxName {
		return in, invalid("name is longer than %d characters", MaxName)
	}
	if strings.TrimSpace(in.Prompt) == "" {
		return in, invalid("prompt is empty")
	}
	if len(in.Prompt) > MaxPrompt {
		return in, invalid("prompt is longer than %d bytes", MaxPrompt)
	}
	if in.If != nil && in.Until != nil {
		return in, invalid("use if or until, not both")
	}
	for _, c := range []*session.ScheduleCondition{in.If, in.Until} {
		if c != nil {
			if err := checkCondition(c); err != nil {
				return in, err
			}
		}
	}
	if in.Until != nil {
		// An until schedule polls: by default every 30 seconds for a day.
		if w := in.When; w.In == "" && w.At == "" && w.Every == "" && w.Cron == "" {
			in.When.Every = UntilEvery
		}
		if !Repeats(in.When) {
			return in, invalid("an until schedule polls, so it needs every or cron")
		}
		if in.Ends == nil {
			in.Ends = &session.ScheduleEnds{}
		}
		if in.Ends.After == "" && in.Ends.At == "" {
			in.Ends.After = UntilFor
		}
	}
	k, err := kind(in.When)
	if err != nil {
		return in, err
	}
	loc, err := Location(in.When.TZ)
	if err != nil {
		return in, err
	}
	now = now.In(loc)
	var first time.Time
	switch k {
	case "in":
		d, err := ParseDuration(in.When.In)
		if err != nil {
			return in, err
		}
		first = now.Add(d)
	case "at":
		t, err := ParseAt(in.When.At, loc)
		if err != nil {
			return in, err
		}
		if !t.After(now) {
			return in, invalid("time %q is in the past", in.When.At)
		}
		first = t
	case "every":
		d, err := ParseDuration(in.When.Every)
		if err != nil {
			return in, err
		}
		if d < MinEvery {
			return in, invalid("every must be at least %s", MinEvery)
		}
		first = now.Add(d)
	case "cron":
		c, err := ParseCron(in.When.Cron)
		if err != nil {
			return in, fmt.Errorf("%w: %v", ErrInvalid, err)
		}
		if first = c.Next(now); first.IsZero() {
			return in, invalid("cron %q never fires", in.When.Cron)
		}
	}
	in.EndsAt, in.Remaining = nil, nil
	if e := in.Ends; e != nil {
		if k == "in" || k == "at" {
			return in, invalid("ends only applies to every and cron schedules")
		}
		var end *time.Time
		if e.After != "" {
			d, err := ParseDuration(e.After)
			if err != nil {
				return in, err
			}
			t := now.Add(d)
			end = &t
		}
		if e.At != "" {
			t, err := ParseAt(e.At, loc)
			if err != nil {
				return in, err
			}
			if end == nil || t.Before(*end) {
				end = &t
			}
		}
		if end != nil {
			ms := end.UnixMilli()
			in.EndsAt = &ms
		}
		if e.Times < 0 {
			return in, invalid("ends.times must be positive")
		}
		if e.Times > 0 {
			n := e.Times
			in.Remaining = &n
		}
	}
	in.Status = session.ScheduleActive
	due := first.UnixMilli()
	in.NextDue = &due
	if in.EndsAt != nil && due > *in.EndsAt {
		return in, invalid("the schedule ends before it first fires")
	}
	return in, nil
}

// After records a run at fired (outcome fired or late) and computes the
// next run after now. One-shot schedules, spent run counts and passed end
// times make the schedule done.
func After(s session.Schedule, fired, now time.Time, outcome string) session.Schedule {
	ms := fired.UnixMilli()
	s.LastFired, s.LastOutcome, s.LastError = &ms, outcome, ""
	s.RunCount++
	if s.Remaining != nil {
		n := *s.Remaining - 1
		s.Remaining = &n
	}
	s.NextDue = nextDue(s, now)
	if s.NextDue == nil {
		s.Status = session.ScheduleDone
	}
	return s
}

// Resumed returns s active again with its next run after now; a one-shot
// whose time passed while paused fires at once.
func Resumed(s session.Schedule, now time.Time) session.Schedule {
	s.Status = session.ScheduleActive
	if !Repeats(s.When) {
		if s.NextDue == nil {
			ms := now.UnixMilli()
			s.NextDue = &ms
		}
		return s
	}
	s.NextDue = nextDue(s, now)
	if s.NextDue == nil {
		s.Status = session.ScheduleDone
	}
	return s
}

// nextDue is the first slot of a repeating schedule strictly after now, or
// nil when the schedule is over.
func nextDue(s session.Schedule, now time.Time) *int64 {
	if !Repeats(s.When) || (s.Remaining != nil && *s.Remaining <= 0) {
		return nil
	}
	loc, err := Location(s.When.TZ)
	if err != nil {
		return nil
	}
	now = now.In(loc)
	var next time.Time
	if s.When.Every != "" {
		d, err := ParseDuration(s.When.Every)
		if err != nil {
			return nil
		}
		// Keep the slots on the original grid: last due + k·d.
		base := now
		if s.NextDue != nil {
			base = time.UnixMilli(*s.NextDue).In(loc)
		}
		next = base
		if !next.After(now) {
			k := now.Sub(base)/d + 1
			next = base.Add(k * d)
		}
	} else {
		c, err := ParseCron(s.When.Cron)
		if err != nil {
			return nil
		}
		if next = c.Next(now); next.IsZero() {
			return nil
		}
	}
	if s.EndsAt != nil && next.UnixMilli() > *s.EndsAt {
		return nil
	}
	ms := next.UnixMilli()
	return &ms
}
