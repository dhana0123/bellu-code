package scans

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/scanners/belluscan"
)

// fakeProgress serves one scan from a snapshot and a channel the test drives.
type fakeProgress struct {
	id   string
	snap belluscan.ProgressSnapshot
	ch   chan belluscan.ProgressItem
	last uint64
}

func (f *fakeProgress) SubscribeScan(id string, after uint64) (belluscan.ProgressSnapshot, <-chan belluscan.ProgressItem, func(), bool) {
	if id != f.id {
		return belluscan.ProgressSnapshot{}, nil, func() {}, false
	}
	f.last = after
	s := f.snap
	s.Events = nil
	for _, e := range f.snap.Events {
		if e.Seq > after {
			s.Events = append(s.Events, e)
		}
	}
	return s, f.ch, func() {}, true
}

func evs(n int) []belluscan.ScanEvent {
	var out []belluscan.ScanEvent
	for i := 1; i <= n; i++ {
		out = append(out, belluscan.ScanEvent{Seq: uint64(i), TS: time.Unix(int64(i), 0), Kind: "file", File: "a.go"})
	}
	return out
}

func eventsHandler(f *fakeProgress) http.Handler {
	return rootsHandler(Deps{Progress: f})
}

func TestEventsUnknownScan404(t *testing.T) {
	h := eventsHandler(&fakeProgress{id: "ps_1"})
	if code, _ := do(h, "GET", "/ps_x/events", ""); code != 404 {
		t.Fatalf("code %d", code)
	}
	if code, _ := do(rootsHandler(Deps{}), "GET", "/ps_1/events", ""); code != 404 {
		t.Fatalf("nil progress code %d", code)
	}
}

func TestEventsDisabled404(t *testing.T) {
	h := New(Deps{Orch: noOrch{}, Progress: &fakeProgress{id: "ps_1"}}, false)
	if code, _ := do(h, "GET", "/ps_1/events", ""); code != 404 {
		t.Fatalf("code %d", code)
	}
}

func TestEventsEndedScanSnapshotThenDone(t *testing.T) {
	f := &fakeProgress{id: "ps_1", snap: belluscan.ProgressSnapshot{Percent: 100, HasPercent: true, Events: evs(2), Ended: true, FinalStatus: "succeeded"}}
	r := httptest.NewRequest("GET", Prefix+"/ps_1/events", nil)
	w := httptest.NewRecorder()
	eventsHandler(f).ServeHTTP(w, r)
	body := w.Body.String()
	if w.Code != 200 || w.Header().Get("Content-Type") != "text/event-stream" {
		t.Fatalf("code %d ct %q", w.Code, w.Header().Get("Content-Type"))
	}
	want := []string{`event: progress`, `"percent":100`, "id: 1\nevent: event", "id: 2\nevent: event", `"file":"a.go"`, `event: done`, `"status":"succeeded"`}
	pos := 0
	for _, s := range want {
		i := strings.Index(body[pos:], s)
		if i < 0 {
			t.Fatalf("missing %q in order:\n%s", s, body)
		}
		pos += i
	}
}

func TestEventsLastEventIDSkipsOld(t *testing.T) {
	f := &fakeProgress{id: "ps_1", snap: belluscan.ProgressSnapshot{Events: evs(3), Ended: true, FinalStatus: "failed"}}
	r := httptest.NewRequest("GET", Prefix+"/ps_1/events", nil)
	r.Header.Set("Last-Event-ID", "2")
	w := httptest.NewRecorder()
	eventsHandler(f).ServeHTTP(w, r)
	body := w.Body.String()
	if strings.Contains(body, "id: 1\n") || strings.Contains(body, "id: 2\n") || !strings.Contains(body, "id: 3\n") || f.last != 2 {
		t.Fatalf("last=%d body:\n%s", f.last, body)
	}
	r = httptest.NewRequest("GET", Prefix+"/ps_1/events", nil)
	r.Header.Set("Last-Event-ID", "junk")
	eventsHandler(f).ServeHTTP(httptest.NewRecorder(), r)
	if f.last != 0 {
		t.Fatalf("non-numeric cursor = %d", f.last)
	}
}

func TestEventsRunningScanStreamsThenDone(t *testing.T) {
	f := &fakeProgress{id: "ps_1", ch: make(chan belluscan.ProgressItem, 4),
		snap: belluscan.ProgressSnapshot{Percent: 10, HasPercent: true, Events: evs(1)}}
	srv := httptest.NewServer(eventsHandler(f))
	defer srv.Close()
	resp, err := http.Get(srv.URL + Prefix + "/ps_1/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	next := func(prefix string) string {
		for sc.Scan() {
			if strings.HasPrefix(sc.Text(), prefix) {
				return sc.Text()
			}
		}
		t.Fatalf("stream ended before %q", prefix)
		return ""
	}
	if l := next("data: "); !strings.Contains(l, `"percent":10`) {
		t.Fatalf("first = %s", l)
	}
	next("data: ") // snapshot event
	p, e, d := 55, belluscan.ScanEvent{Seq: 2, TS: time.Unix(2, 0), Kind: "engine_end", Engine: "sast", Status: "ran"}, "succeeded"
	f.ch <- belluscan.ProgressItem{Percent: &p}
	f.ch <- belluscan.ProgressItem{Event: &e}
	f.ch <- belluscan.ProgressItem{Done: &d}
	if l := next("data: "); !strings.Contains(l, `"percent":55`) {
		t.Fatalf("live progress = %s", l)
	}
	if l := next("data: "); !strings.Contains(l, `"seq":2`) || !strings.Contains(l, `"engine":"sast"`) {
		t.Fatalf("live event = %s", l)
	}
	if l := next("data: "); !strings.Contains(l, `"status":"succeeded"`) {
		t.Fatalf("done = %s", l)
	}
	if sc.Scan() && strings.TrimSpace(sc.Text()) != "" {
		t.Fatalf("data after done: %q", sc.Text())
	}
}
