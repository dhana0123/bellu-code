package scans

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/scanners/belluscan"
	"github.com/dhana0123/bellu-code/internal/store/sqlite"
	sqlitemigrations "github.com/dhana0123/bellu-code/migrations/sqlite"
)

type sseMsg struct{ name, data string }

// readSSE reads messages until the stream closes (or ctx expires, which fails).
func readSSE(rt *rapid.T, body *bufio.Scanner) []sseMsg {
	var out []sseMsg
	var cur sseMsg
	for body.Scan() {
		l := body.Text()
		switch {
		case strings.HasPrefix(l, "event: "):
			cur.name = strings.TrimPrefix(l, "event: ")
		case strings.HasPrefix(l, "data: "):
			cur.data = strings.TrimPrefix(l, "data: ")
		case l == "" && cur.name != "":
			out = append(out, cur)
			cur = sseMsg{}
		}
	}
	if err := body.Err(); err != nil {
		rt.Fatalf("stream read: %v (got %v)", err, out)
	}
	return out
}

type progItem struct {
	percent int // used when isEvent is false
	isEvent bool
}

// Feature: project-scan-dashboard, Property 20: Event stream snapshot-then-tail
// **Validates: Requirements 7.5, 7.6, 7.7**
func TestPropertyEventStreamSnapshotThenTail(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, t.TempDir(), "ws1", sqlite.Options{Migrations: sqlitemigrations.FS})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	store, err := belluscan.OpenScanRootStore(ctx, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(rootsHandler(Deps{Progress: store}))
	t.Cleanup(srv.Close)

	var n atomic.Int64
	itemGen := rapid.Custom(func(rt *rapid.T) progItem {
		return progItem{percent: rapid.IntRange(0, 100).Draw(rt, "pct"), isEvent: rapid.Bool().Draw(rt, "isEvent")}
	})
	apply := func(id string, i int, it progItem) {
		pl := belluscan.ProgressLine{SchemaVersion: 1, Type: "event", TS: time.Unix(int64(i+1), 0).UTC().Format(time.RFC3339Nano)}
		if it.isEvent {
			pl.Event = &belluscan.ScanEventWire{Kind: belluscan.EventFile, Path: fmt.Sprintf("f%d.go", i)}
		} else {
			p := it.percent
			pl.Type, pl.Percent = "progress", &p
		}
		store.ApplyProgress(id, pl)
	}

	rapid.Check(t, func(rt *rapid.T) {
		pre := rapid.SliceOfN(itemGen, 0, 40).Draw(rt, "pre")
		post := rapid.SliceOfN(itemGen, 0, 40).Draw(rt, "post")
		ended := rapid.Bool().Draw(rt, "ended")
		final := rapid.SampledFrom([]string{belluscan.StatusSucceeded, belluscan.StatusFailed}).Draw(rt, "final")
		id := fmt.Sprintf("ps_snap%d", n.Add(1))

		store.BeginScan(id)
		var want []sseMsg
		cur, has, seq := 0, false, 0
		var preEvents []sseMsg
		for i, it := range pre {
			apply(id, i, it)
			if it.isEvent {
				seq++
				preEvents = append(preEvents, evMsg(seq, i))
			} else if !has || it.percent > cur {
				cur, has = it.percent, true
			}
		}
		if has {
			want = append(want, pctMsg(cur))
		}
		want = append(want, preEvents...)
		if ended {
			store.MarkScanEnded(id, final, "")
			want = append(want, doneMsg(final))
		}

		reqCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(reqCtx, "GET", srv.URL+Prefix+"/"+id+"/events", nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			rt.Fatal(err)
		}
		defer resp.Body.Close()
		// Headers are flushed after the subscription, so everything applied
		// from here on must arrive as live items.
		if !ended {
			for j, it := range post {
				i := len(pre) + j
				apply(id, i, it)
				if it.isEvent {
					seq++
					want = append(want, evMsg(seq, i))
				} else if !has || it.percent > cur {
					cur, has = it.percent, true
					want = append(want, pctMsg(cur))
				}
			}
			store.MarkScanEnded(id, final, "")
			want = append(want, doneMsg(final))
		}
		got := readSSE(rt, bufio.NewScanner(resp.Body))
		if len(got) != len(want) {
			rt.Fatalf("got %d messages, want %d\ngot:  %v\nwant: %v", len(got), len(want), got, want)
		}
		for i := range want {
			if got[i].name != want[i].name || !sameJSON(got[i].data, want[i].data) {
				rt.Fatalf("message %d = %v, want %v", i, got[i], want[i])
			}
		}
	})
}

func pctMsg(p int) sseMsg { return sseMsg{"progress", fmt.Sprintf(`{"percent":%d}`, p)} }
func doneMsg(s string) sseMsg {
	return sseMsg{"done", fmt.Sprintf(`{"status":%q}`, s)}
}
func evMsg(seq, i int) sseMsg {
	return sseMsg{"event", fmt.Sprintf(`{"seq":%d,"ts":%q,"kind":"file","file":"f%d.go"}`,
		seq, ts(time.Unix(int64(i+1), 0).UTC()), i)}
}

func sameJSON(a, b string) bool {
	var x, y any
	if json.Unmarshal([]byte(a), &x) != nil || json.Unmarshal([]byte(b), &y) != nil {
		return false
	}
	xa, _ := json.Marshal(x)
	ya, _ := json.Marshal(y)
	return string(xa) == string(ya)
}
