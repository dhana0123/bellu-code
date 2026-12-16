package event

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

type sseFrame struct {
	id   string
	typ  string
	data string
}

// openStream connects to the handler and returns a frame reader plus a
// function that ends the connection.
func openStream(t fataler, srv *httptest.Server, header, query string) (func() sseFrame, func()) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	u := srv.URL
	if query != "" {
		u += "?last_event_id=" + query
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if header != "" {
		req.Header.Set("Last-Event-ID", header)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	sc := bufio.NewScanner(resp.Body)
	next := func() sseFrame {
		var f sseFrame
		for sc.Scan() {
			line := sc.Text()
			switch {
			case line == "":
				return f
			case strings.HasPrefix(line, "id: "):
				f.id = line[4:]
			case strings.HasPrefix(line, "event: "):
				f.typ = line[7:]
			case strings.HasPrefix(line, "data: "):
				f.data = line[6:]
			}
		}
		t.Fatalf("stream ended early: %v", sc.Err())
		return f
	}
	return next, func() { cancel(); resp.Body.Close() }
}

// checkReplay connects with the given resume cursor and checks the exact
// frames: connected, optional resync, replay (want), then live events.
func checkReplay(t fataler, bus *Bus, header, query string, wantResync bool, wantOldest uint64, want []uint64, liveCount int) {
	srv := httptest.NewServer(NewSSEHandler(bus, nil))
	defer srv.Close()
	next, stop := openStream(t, srv, header, query)
	defer stop()

	if f := next(); f.typ != TypeServerConnected || f.id != "" {
		t.Fatalf("first frame = %+v, want id-less %s", f, TypeServerConnected)
	}
	if wantResync {
		f := next()
		if f.typ != TypeServerResync || f.id != "" {
			t.Fatalf("frame after connected = %+v, want id-less %s", f, TypeServerResync)
		}
		var d struct {
			OldestID uint64 `json:"oldest_id"`
		}
		if err := json.Unmarshal([]byte(f.data), &d); err != nil || d.OldestID != wantOldest {
			t.Fatalf("resync data %q (err %v), want oldest_id %d", f.data, err, wantOldest)
		}
	}
	// Live events published after the connection is established. They must
	// arrive after the replay, once each, in order.
	var live []uint64
	for i := 0; i < liveCount; i++ {
		live = append(live, bus.Publish("test", nil).ID)
	}
	for _, id := range append(append([]uint64(nil), want...), live...) {
		f := next()
		if f.typ == TypeServerResync {
			t.Fatalf("unexpected extra resync (header=%q query=%q)", header, query)
		}
		if f.id != strconv.FormatUint(id, 10) {
			t.Fatalf("header=%q query=%q: got frame id %q, want %d", header, query, f.id, id)
		}
	}
}

// Feature: bellu-code-clean-rebuild, Property 11: Replay is exact.
//
// **Validates: Requirements 11.4, 11.6**
func TestPropertyReplayIsExact(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		bus := New()
		n := rapid.IntRange(1, RingSize+300).Draw(t, "history")
		for i := 0; i < n; i++ {
			bus.Publish("test", nil)
		}
		ring := bus.Snapshot()
		oldest, cur := ring[0].ID, ring[len(ring)-1].ID

		lo := uint64(0)
		if oldest > 60 {
			lo = oldest - 60
		}
		last := uint64(rapid.Int64Range(int64(lo), int64(cur+60)).Draw(t, "last"))
		inRing := last+1 >= oldest && last <= cur

		var want []uint64
		if inRing {
			for _, e := range ring {
				if e.ID > last {
					want = append(want, e.ID)
				}
			}
		}
		header, query := strconv.FormatUint(last, 10), ""
		if rapid.Bool().Draw(t, "useQuery") {
			header, query = "", header
		}
		checkReplay(t, bus, header, query, !inRing, oldest, want, rapid.IntRange(0, 5).Draw(t, "live"))
	})
}

// Fixed resume cases, mirroring the bellud resume test: zero cursor,
// cursor beyond the newest id, and unparseable values.
func TestReplayFixedExamples(t *testing.T) {
	bus := New()
	for i := 0; i < RingSize+10; i++ {
		bus.Publish("test", nil)
	}

	t.Run("evicted cursor", func(t *testing.T) {
		checkReplay(t, bus, "1", "", true, bus.Snapshot()[0].ID, nil, 1)
	})
	t.Run("cursor at newest replays nothing", func(t *testing.T) {
		checkReplay(t, bus, strconv.FormatUint(bus.Snapshot()[RingSize-1].ID, 10), "", false, 0, nil, 2)
	})
	t.Run("cursor just before oldest replays whole ring", func(t *testing.T) {
		r := bus.Snapshot()
		var want []uint64
		for _, e := range r {
			want = append(want, e.ID)
		}
		checkReplay(t, bus, strconv.FormatUint(r[0].ID-1, 10), "", false, r[0].ID, want, 0)
	})
	t.Run("cursor beyond newest", func(t *testing.T) {
		r := bus.Snapshot()
		checkReplay(t, bus, strconv.FormatUint(r[len(r)-1].ID+1000, 10), "", true, r[0].ID, nil, 1)
	})
	for _, bad := range []string{"junk", "-1", "1.5", "abc12", "99999999999999999999999"} {
		t.Run("unparseable "+bad, func(t *testing.T) {
			checkReplay(t, bus, bad, "", true, bus.Snapshot()[0].ID, nil, 1)
		})
	}
}

// fataler is the subset of testing.TB shared by *testing.T and *rapid.T.
type fataler interface {
	Fatal(args ...any)
	Fatalf(format string, args ...any)
}
