package websearch

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/question"
)

// memSettings is an in-memory SettingStore.
type memSettings struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *memSettings) GetSetting(_ context.Context, k string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[k]
	return v, ok, nil
}

func (s *memSettings) SetSetting(_ context.Context, k, v string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]string{}
	}
	s.m[k] = v
	return nil
}

func (s *memSettings) get() string {
	v, _, _ := s.GetSetting(context.Background(), SettingKey)
	return v
}

// fakeBackend answers from a function and counts calls.
type fakeBackend struct {
	id, name string
	ready    *bool
	mu       sync.Mutex
	calls    int
	fn       func(ctx context.Context, q string) ([]Result, error)
}

func (f *fakeBackend) ID() string   { return f.id }
func (f *fakeBackend) Name() string { return f.name }
func (f *fakeBackend) Search(ctx context.Context, q string) ([]Result, error) {
	f.mu.Lock()
	f.calls++
	fn := f.fn
	f.mu.Unlock()
	if fn == nil {
		return []Result{{Title: f.name, URL: "https://" + f.id + ".test/" + q}}, nil
	}
	return fn(ctx, q)
}

func (f *fakeBackend) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type readyBackend struct{ *fakeBackend }

func (r readyBackend) Ready() bool { return *r.ready }

func newService(bs ...Backend) (*Service, *memSettings, *question.Manager) {
	st := &memSettings{}
	qm := question.New(nil)
	return &Service{Backends: bs, Settings: st, Questions: qm, Pick: func(int) int { return 0 }}, st, qm
}

// answerNext waits for the next pending question and runs reply on it.
func answerNext(t *testing.T, qm *question.Manager, reply func(question.Request)) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if l := qm.List(""); len(l) > 0 {
			reply(l[0])
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("no question was asked")
}

type outcome struct {
	backend string
	res     []Result
	err     error
}

func searchAsync(s *Service, session, q string) chan outcome {
	ch := make(chan outcome, 1)
	go func() {
		b, r, err := s.Search(context.Background(), session, q)
		ch <- outcome{b, r, err}
	}()
	return ch
}

func pickAnswer(t *testing.T, qm *question.Manager, label string) {
	answerNext(t, qm, func(r question.Request) {
		if r.Kind != question.KindWebsearch || r.CallID != "" {
			t.Errorf("request kind %q call %q", r.Kind, r.CallID)
		}
		if err := question.Validate(r.Items); err != nil {
			t.Errorf("consent question breaks the limits: %v", err)
		}
		if err := qm.Answer(r.ID, question.Reply{Answers: [][]string{{label}}}); err != nil {
			t.Error(err)
		}
	})
}

func TestConsentAllowStoresRotate(t *testing.T) {
	exa := &fakeBackend{id: "exa", name: "Exa"}
	s, st, qm := newService(exa)
	ch := searchAsync(s, "s1", "go")
	if exa.count() != 0 {
		t.Fatal("searched before consent")
	}
	pickAnswer(t, qm, optAllow)
	o := <-ch
	if o.err != nil || o.backend != "exa" || len(o.res) != 1 {
		t.Fatalf("got %+v", o)
	}
	if st.get() != `"rotate"` {
		t.Fatalf("stored %q", st.get())
	}
	// The stored choice is used without asking again.
	if _, _, err := s.Search(context.Background(), "s1", "again"); err != nil {
		t.Fatal(err)
	}
	if len(qm.List("")) != 0 {
		t.Fatal("asked twice")
	}
}

func TestConsentChooseBackend(t *testing.T) {
	exa := &fakeBackend{id: "exa", name: "Exa"}
	tav := &fakeBackend{id: "tavily", name: "Tavily"}
	s, st, qm := newService(exa, tav)
	ch := searchAsync(s, "s1", "go")
	pickAnswer(t, qm, optChoose)
	pickAnswer(t, qm, "Tavily")
	o := <-ch
	if o.err != nil || o.backend != "tavily" || exa.count() != 0 {
		t.Fatalf("got %+v, exa calls %d", o, exa.count())
	}
	if st.get() != `"tavily"` {
		t.Fatalf("stored %q", st.get())
	}
}

func TestConsentDisable(t *testing.T) {
	exa := &fakeBackend{id: "exa", name: "Exa"}
	s, st, qm := newService(exa)
	ch := searchAsync(s, "s1", "go")
	pickAnswer(t, qm, optDisable)
	if o := <-ch; !errors.Is(o.err, ErrDisabled) || o.err.Error() != "Web search is disabled" {
		t.Fatalf("got %v", o.err)
	}
	if st.get() != `"off"` {
		t.Fatalf("stored %q", st.get())
	}
	if _, _, err := s.Search(context.Background(), "s1", "x"); !errors.Is(err, ErrDisabled) {
		t.Fatalf("second call: %v", err)
	}
	if len(qm.List("")) != 0 || exa.count() != 0 {
		t.Fatal("asked or searched while disabled")
	}
}

func TestConsentDismissAndTimeout(t *testing.T) {
	exa := &fakeBackend{id: "exa", name: "Exa"}
	s, st, qm := newService(exa)
	ch := searchAsync(s, "s1", "go")
	answerNext(t, qm, func(r question.Request) { _ = qm.Dismiss(r.ID, "not now") })
	if o := <-ch; !errors.Is(o.err, ErrCancelled) || o.err.Error() != "Web search cancelled" {
		t.Fatalf("dismiss: %v", o.err)
	}
	s.ConsentWait = 30 * time.Millisecond
	if _, _, err := s.Search(context.Background(), "s1", "go"); !errors.Is(err, ErrCancelled) {
		t.Fatalf("timeout: %v", err)
	}
	if st.get() != "" || exa.count() != 0 || len(qm.List("")) != 0 {
		t.Fatalf("stored %q, calls %d, pending %d", st.get(), exa.count(), len(qm.List("")))
	}
}

func TestConfigWinsOverStored(t *testing.T) {
	exa := &fakeBackend{id: "exa", name: "Exa"}
	tav := &fakeBackend{id: "tavily", name: "Tavily"}
	s, st, qm := newService(exa, tav)
	_ = st.SetSetting(context.Background(), SettingKey, `"tavily"`)
	s.Configured = func() Selection { return "exa" }
	if b, _, err := s.Search(context.Background(), "s1", "q"); err != nil || b != "exa" {
		t.Fatalf("got %s %v", b, err)
	}
	s.Configured = func() Selection { return SelectionOff }
	if _, _, err := s.Search(context.Background(), "s1", "q"); !errors.Is(err, ErrDisabled) {
		t.Fatalf("got %v", err)
	}
	if len(qm.List("")) != 0 || tav.count() != 0 {
		t.Fatal("config choice was not used")
	}
}

func TestResultsCappedAndTimeout(t *testing.T) {
	many := &fakeBackend{id: "exa", name: "Exa", fn: func(context.Context, string) ([]Result, error) {
		return make([]Result, 20), nil
	}}
	s, _, _ := newService(many)
	s.Configured = func() Selection { return "exa" }
	if _, res, err := s.Search(context.Background(), "s", "q"); err != nil || len(res) != MaxResults {
		t.Fatalf("got %d results, %v", len(res), err)
	}
	many.fn = func(ctx context.Context, _ string) ([]Result, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	s.CallTimeout = 20 * time.Millisecond
	_, _, err := s.Search(context.Background(), "s", "q")
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("got %v", err)
	}
}

func TestRotateAffinityAndCooldown(t *testing.T) {
	now := time.Unix(1000, 0)
	var aErr, bErr error
	a := &fakeBackend{id: "a", name: "A", fn: func(context.Context, string) ([]Result, error) { return []Result{{URL: "a"}}, aErr }}
	b := &fakeBackend{id: "b", name: "B", fn: func(context.Context, string) ([]Result, error) { return []Result{{URL: "b"}}, bErr }}
	s, _, _ := newService(a, b)
	s.Configured = func() Selection { return SelectionRotate }
	s.Now = func() time.Time { return now }
	ctx := context.Background()

	if id, _, _ := s.Search(ctx, "s1", "q"); id != "a" {
		t.Fatalf("first pick %s", id)
	}
	// a fails with a rate limit: b answers and becomes the session's backend.
	aErr = &StatusError{Backend: "A", Status: 429, RetryAfter: 30 * time.Second}
	if id, _, err := s.Search(ctx, "s1", "q"); err != nil || id != "b" {
		t.Fatalf("failover gave %s %v", id, err)
	}
	aErr = nil
	now = now.Add(31 * time.Second) // a has rested, but s1 keeps b
	if id, _, _ := s.Search(ctx, "s1", "q"); id != "b" {
		t.Fatalf("affinity lost: %s", id)
	}
	// Both fail: the last error comes back and both rest.
	aErr = &StatusError{Backend: "A", Status: 503}
	bErr = &StatusError{Backend: "B", Status: 500}
	if _, _, err := s.Search(ctx, "s1", "q"); err == nil || !strings.Contains(err.Error(), "HTTP 503") {
		t.Fatalf("got %v", err)
	}
	aErr, bErr = nil, nil
	if _, _, err := s.Search(ctx, "s1", "q"); err == nil || !strings.Contains(err.Error(), "resting") {
		t.Fatalf("resting: %v", err)
	}
	now = now.Add(DefaultCooldown)
	if _, _, err := s.Search(ctx, "s1", "q"); err != nil {
		t.Fatalf("after rest: %v", err)
	}
}

func TestRotateSkipsUnready(t *testing.T) {
	no := false
	k := readyBackend{&fakeBackend{id: "k", name: "K", ready: &no}}
	f := &fakeBackend{id: "f", name: "F"}
	s, _, _ := newService(k, f)
	s.Configured = func() Selection { return SelectionRotate }
	if id, _, err := s.Search(context.Background(), "s", "q"); err != nil || id != "f" || k.count() != 0 {
		t.Fatalf("got %s %v", id, err)
	}
}

func TestRetryAfter(t *testing.T) {
	now := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for v, want := range map[string]time.Duration{
		"":                              0,
		"12":                            12 * time.Second,
		"-3":                            0,
		"soon":                          0,
		"Wed, 01 Jan 2025 00:00:30 GMT": 30 * time.Second,
	} {
		if got := RetryAfter(v, now); got != want {
			t.Errorf("%q: %s, want %s", v, got, want)
		}
	}
}
