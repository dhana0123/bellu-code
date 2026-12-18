package schedule

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/session"
)

func TestParseDuration(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"90s": 90 * time.Second, "1h30m": 90 * time.Minute, "5 minutes": 5 * time.Minute,
		"2 hours": 2 * time.Hour, "1 day": 24 * time.Hour, "3d": 72 * time.Hour, "1.5 hours": 90 * time.Minute,
	} {
		if got, err := ParseDuration(in); err != nil || got != want {
			t.Errorf("%q = %v %v, want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "soon", "-5m", "0s", "5 fortnights", "five minutes"} {
		if _, err := ParseDuration(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: err = %v", bad, err)
		}
	}
}

func TestCronNext(t *testing.T) {
	utc := time.UTC
	base := time.Date(2026, 3, 6, 10, 17, 30, 0, utc) // a Friday
	for expr, want := range map[string]time.Time{
		"* * * * *":    time.Date(2026, 3, 6, 10, 18, 0, 0, utc),
		"*/15 * * * *": time.Date(2026, 3, 6, 10, 30, 0, 0, utc),
		"0 9 * * 1-5":  time.Date(2026, 3, 9, 9, 0, 0, 0, utc), // next Monday
		"0 9 * * MON":  time.Date(2026, 3, 9, 9, 0, 0, 0, utc),
		"30 10 6 3 *":  time.Date(2027, 3, 6, 10, 30, 0, 0, utc).AddDate(-1, 0, 0),
		"0 0 1 * *":    time.Date(2026, 4, 1, 0, 0, 0, 0, utc),
		"@daily":       time.Date(2026, 3, 7, 0, 0, 0, 0, utc),
		"0 12 * * 7":   time.Date(2026, 3, 8, 12, 0, 0, 0, utc), // 7 is Sunday
		"0 0 13 * 5":   time.Date(2026, 3, 13, 0, 0, 0, 0, utc), // the 13th or a Friday: next is Fri 13th
		"5/20 * * * *": time.Date(2026, 3, 6, 10, 25, 0, 0, utc),
	} {
		c, err := ParseCron(expr)
		if err != nil {
			t.Fatalf("%q: %v", expr, err)
		}
		if got := c.Next(base); !got.Equal(want) {
			t.Errorf("%q: next %v, want %v", expr, got, want)
		}
	}
	for _, bad := range []string{"", "* * * *", "60 * * * *", "* 24 * * *", "* * 0 * *", "* * * 13 *", "*/0 * * * *", "a * * * *"} {
		if _, err := ParseCron(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
	if c, _ := ParseCron("0 0 30 2 *"); !c.Next(base).IsZero() {
		t.Error("Feb 30 fired")
	}
}

func TestPlan(t *testing.T) {
	now := time.Date(2026, 3, 6, 10, 0, 0, 0, time.UTC)
	p, err := Plan(session.Schedule{Prompt: "check", When: session.ScheduleWhen{In: "20 minutes"}}, now)
	if err != nil || *p.NextDue != now.Add(20*time.Minute).UnixMilli() || p.Status != session.ScheduleActive {
		t.Fatalf("in: %+v %v", p, err)
	}
	p, err = Plan(session.Schedule{Prompt: "x", When: session.ScheduleWhen{Every: "1 hour"},
		Ends: &session.ScheduleEnds{Times: 3, After: "8 hours"}}, now)
	if err != nil || *p.Remaining != 3 || *p.EndsAt != now.Add(8*time.Hour).UnixMilli() {
		t.Fatalf("every: %+v %v", p, err)
	}
	p, err = Plan(session.Schedule{Prompt: "x", When: session.ScheduleWhen{At: "2026-03-06T18:30", TZ: "Asia/Kolkata"}}, now)
	if err != nil || *p.NextDue != time.Date(2026, 3, 6, 13, 0, 0, 0, time.UTC).UnixMilli() {
		t.Fatalf("at with tz: %+v %v", p, err)
	}
	for name, bad := range map[string]session.Schedule{
		"no when":    {Prompt: "x"},
		"two whens":  {Prompt: "x", When: session.ScheduleWhen{In: "5m", Every: "5m"}},
		"no prompt":  {When: session.ScheduleWhen{In: "5m"}},
		"too often":  {Prompt: "x", When: session.ScheduleWhen{Every: "10s"}},
		"past":       {Prompt: "x", When: session.ScheduleWhen{At: "2020-01-01T00:00"}},
		"bad zone":   {Prompt: "x", When: session.ScheduleWhen{Cron: "* * * * *", TZ: "Mars/Base"}},
		"ends once":  {Prompt: "x", When: session.ScheduleWhen{In: "5m"}, Ends: &session.ScheduleEnds{Times: 2}},
		"ends early": {Prompt: "x", When: session.ScheduleWhen{Every: "1h"}, Ends: &session.ScheduleEnds{After: "10 minutes"}},
	} {
		if _, err := Plan(bad, now); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func newStore(t *testing.T) (*session.Store, string) {
	t.Helper()
	ctx := context.Background()
	db, err := session.Open(ctx, filepath.Join(t.TempDir(), "bellu.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`INSERT INTO project (id, root, name, time_created) VALUES ('prj_1','/a','a',1)`); err != nil {
		t.Fatal(err)
	}
	st := session.NewStore(db, nil)
	s, err := st.CreateSession(ctx, session.CreateSession{ProjectID: "prj_1"})
	if err != nil {
		t.Fatal(err)
	}
	return st, s.ID
}

type fired struct {
	mu   sync.Mutex
	got  []string
	fail error
}

func (f *fired) fire(_ context.Context, sc session.Schedule) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return f.fail
	}
	f.got = append(f.got, sc.ID)
	return nil
}

func TestRunnerFiresOnceAndRepeats(t *testing.T) {
	ctx := context.Background()
	st, sid := newStore(t)
	now := time.Date(2026, 3, 6, 10, 0, 0, 0, time.UTC)
	f := &fired{}
	r := &Runner{Store: st, Fire: f.fire, Now: func() time.Time { return now }}
	once, _ := Plan(session.Schedule{SessionID: sid, Prompt: "once", When: session.ScheduleWhen{In: "5m"}}, now)
	once, _ = st.CreateSchedule(ctx, once)
	every, _ := Plan(session.Schedule{SessionID: sid, Prompt: "tick", When: session.ScheduleWhen{Every: "10m"},
		Ends: &session.ScheduleEnds{Times: 2}}, now)
	every, _ = st.CreateSchedule(ctx, every)

	if err := r.Tick(ctx); err != nil || len(f.got) != 0 {
		t.Fatalf("fired early: %v %v", f.got, err)
	}
	now = now.Add(5 * time.Minute)
	_ = r.Tick(ctx)
	if g, _ := st.GetSchedule(ctx, once.ID); g.Status != session.ScheduleDone || g.RunCount != 1 || g.LastOutcome != session.ScheduleFired {
		t.Fatalf("one-shot after firing: %+v", g)
	}
	now = now.Add(5 * time.Minute)
	_ = r.Tick(ctx)
	now = now.Add(time.Hour) // the server was down: fires once, late, then the count is spent
	_ = r.Tick(ctx)
	g, _ := st.GetSchedule(ctx, every.ID)
	if g.Status != session.ScheduleDone || g.RunCount != 2 || g.LastOutcome != session.ScheduleLate || *g.Remaining != 0 {
		t.Fatalf("every after two runs: %+v", g)
	}
	if len(f.got) != 3 {
		t.Fatalf("fired %v", f.got)
	}
	_ = r.Tick(ctx)
	if len(f.got) != 3 {
		t.Fatal("a done schedule fired")
	}
}

func TestRunnerFailureRetriesOneShot(t *testing.T) {
	ctx := context.Background()
	st, sid := newStore(t)
	now := time.Date(2026, 3, 6, 10, 0, 0, 0, time.UTC)
	f := &fired{fail: errors.New("busy")}
	r := &Runner{Store: st, Fire: f.fire, Now: func() time.Time { return now }}
	sc, _ := Plan(session.Schedule{SessionID: sid, Prompt: "x", When: session.ScheduleWhen{In: "1m"}}, now)
	sc, _ = st.CreateSchedule(ctx, sc)
	now = now.Add(time.Minute)
	_ = r.Tick(ctx)
	g, _ := st.GetSchedule(ctx, sc.ID)
	if g.Status != session.ScheduleActive || g.LastOutcome != session.ScheduleFailed || *g.NextDue != now.Add(RetryAfter).UnixMilli() {
		t.Fatalf("after failure: %+v", g)
	}
	f.fail = nil
	now = now.Add(RetryAfter)
	_ = r.Tick(ctx)
	if g, _ := st.GetSchedule(ctx, sc.ID); g.Status != session.ScheduleDone || g.RunCount != 1 {
		t.Fatalf("after retry: %+v", g)
	}
}

func TestPausedAndDeletedDoNotFire(t *testing.T) {
	ctx := context.Background()
	st, sid := newStore(t)
	now := time.Date(2026, 3, 6, 10, 0, 0, 0, time.UTC)
	f := &fired{}
	r := &Runner{Store: st, Fire: f.fire, Now: func() time.Time { return now }}
	sc, _ := Plan(session.Schedule{SessionID: sid, Prompt: "x", When: session.ScheduleWhen{Cron: "*/5 * * * *"}}, now)
	sc, _ = st.CreateSchedule(ctx, sc)
	sc.Status = session.SchedulePaused
	_, _ = st.SaveSchedule(ctx, sc)
	now = now.Add(30 * time.Minute)
	_ = r.Tick(ctx)
	if len(f.got) != 0 {
		t.Fatal("paused schedule fired")
	}
	sc = Resumed(sc, now)
	if *sc.NextDue != now.Add(5*time.Minute).UnixMilli() {
		t.Fatalf("resumed next = %v", time.UnixMilli(*sc.NextDue))
	}
	_, _ = st.SaveSchedule(ctx, sc)
	if err := st.DeleteSession(ctx, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetSchedule(ctx, sc.ID); !errors.Is(err, session.ErrNotFound) {
		t.Fatalf("schedule survived its session: %v", err)
	}
}
