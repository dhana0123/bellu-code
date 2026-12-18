package schedule

import (
	"context"
	"errors"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/session"
)

// LateAfter is how far past its time a run counts as late (the server was
// down or busy when it fell due).
const LateAfter = 2 * time.Minute

// RetryAfter is the wait before a one-shot whose prompt could not be sent
// is tried again.
const RetryAfter = time.Minute

// MaxIdle is the longest the loop sleeps without looking at the store, so a
// schedule written by another process is picked up.
const MaxIdle = time.Minute

// Runner fires due schedules. Missed slots of a repeating schedule are not
// replayed: it fires once, marked late, and continues at its next slot.
type Runner struct {
	Store *session.Store
	// Fire sends the schedule's prompt to its session.
	Fire func(ctx context.Context, sc session.Schedule) error
	// Check runs the condition of a schedule that has one; nil makes every
	// check fail.
	Check func(ctx context.Context, sc session.Schedule) (CheckResult, error)
	// Now is the clock; nil uses time.Now.
	Now func() time.Time
	// Logf receives failures; nil drops them.
	Logf func(format string, args ...any)

	wake chan struct{}
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *Runner) logf(format string, args ...any) {
	if r.Logf != nil {
		r.Logf(format, args...)
	}
}

func (r *Runner) wakeChan() chan struct{} {
	if r.wake == nil {
		r.wake = make(chan struct{}, 1)
	}
	return r.wake
}

// Wake makes the loop look at the store again, after a schedule changed.
func (r *Runner) Wake() {
	if r == nil {
		return
	}
	select {
	case r.wakeChan() <- struct{}{}:
	default:
	}
}

// Run fires schedules until ctx ends.
func (r *Runner) Run(ctx context.Context) {
	wake := r.wakeChan()
	for {
		if err := r.Tick(ctx); err != nil && ctx.Err() == nil {
			r.logf("schedule: %v", err)
		}
		wait := MaxIdle
		if next, ok, err := r.Store.NextScheduleDue(ctx); err == nil && ok {
			if d := time.Until(time.UnixMilli(next)); d < wait {
				wait = max(d, 50*time.Millisecond)
			}
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-wake:
		case <-t.C:
		}
		t.Stop()
	}
}

// Tick fires every schedule due now once and returns how many it handled.
func (r *Runner) Tick(ctx context.Context) error {
	now := r.now()
	due, err := r.Store.DueSchedules(ctx, now.UnixMilli())
	if err != nil {
		return err
	}
	var errs []error
	for _, sc := range due {
		if err := r.fire(ctx, sc, now); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (r *Runner) fire(ctx context.Context, sc session.Schedule, now time.Time) error {
	at := time.UnixMilli(*sc.NextDue)
	outcome := session.ScheduleFired
	if now.Sub(at) > LateAfter {
		outcome = session.ScheduleLate
	}
	cond, until := Condition(sc)
	if sc.EndsAt != nil && at.UnixMilli() > *sc.EndsAt {
		sc.Status, sc.NextDue = session.ScheduleDone, nil
		if until {
			sc.LastOutcome = session.ScheduleExpired
		}
		_, err := r.Store.SaveSchedule(ctx, sc)
		return err
	}
	send := sc
	if cond != nil {
		res, err := r.check(ctx, sc)
		sc.CheckCount++
		if err != nil || !res.Wake {
			if err != nil {
				r.logf("schedule %s: check: %v", sc.ID, err)
				sc.LastOutcome, sc.LastError = session.ScheduleFailed, err.Error()
			} else {
				sc.LastOutcome, sc.LastError, sc.CheckState, sc.LastOutput = session.ScheduleChecked, "", res.State, res.Output
			}
			sc.NextDue = nextDue(sc, now)
			if sc.NextDue == nil {
				sc.Status = session.ScheduleDone
				if until && err == nil {
					sc.LastOutcome = session.ScheduleExpired
				}
			}
			_, serr := r.Store.SaveSchedule(ctx, sc)
			if errors.Is(serr, session.ErrNotFound) {
				return nil
			}
			return serr
		}
		sc.CheckState, sc.LastOutput = res.State, res.Output
		if res.Message != "" {
			send.Prompt = sc.Prompt + "\n\n" + res.Message
		}
	}
	if err := r.Fire(ctx, send); err != nil {
		if errors.Is(err, session.ErrNotFound) {
			return nil // the session is gone; its schedules went with it
		}
		r.logf("schedule %s: %v", sc.ID, err)
		sc.LastOutcome, sc.LastError = session.ScheduleFailed, err.Error()
		if Repeats(sc.When) {
			sc.NextDue = nextDue(sc, now)
		} else {
			next := now.Add(RetryAfter).UnixMilli()
			sc.NextDue = &next
		}
		if sc.NextDue == nil {
			sc.Status = session.ScheduleDone
		}
		_, serr := r.Store.SaveSchedule(ctx, sc)
		return serr
	}
	sc = After(sc, now, now, outcome)
	if until {
		// The condition passed: the schedule's work is done.
		sc.Status, sc.NextDue = session.ScheduleDone, nil
	}
	_, err := r.Store.SaveSchedule(ctx, sc)
	if errors.Is(err, session.ErrNotFound) {
		return nil // deleted while it fired
	}
	return err
}

func (r *Runner) check(ctx context.Context, sc session.Schedule) (CheckResult, error) {
	if r.Check == nil {
		return CheckResult{}, errors.New("conditions are not available")
	}
	return r.Check(ctx, sc)
}
