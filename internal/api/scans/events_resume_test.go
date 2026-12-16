package scans

import (
	"context"
	"fmt"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/scanners/belluscan"
	"github.com/dhana0123/bellu-code/internal/store/sqlite"
	sqlitemigrations "github.com/dhana0123/bellu-code/migrations/sqlite"
)

var sseEventID = regexp.MustCompile(`(?m)^id: (\d+)$`)

// Feature: project-scan-dashboard, Property 21: Last-Event-ID resumption
// Validates: Requirements 7.8
func TestResumeLastEventIDProperty(t *testing.T) {
	db, err := sqlite.Open(context.Background(), t.TempDir(), "ws1", sqlite.Options{Migrations: sqlitemigrations.FS})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	store, err := belluscan.OpenScanRootStore(context.Background(), db, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := rootsHandler(Deps{Progress: store})
	iter := 0

	rapid.Check(t, func(rt *rapid.T) {
		iter++
		scanID := fmt.Sprintf("ps_%d", iter)
		n := rapid.IntRange(0, 600).Draw(rt, "n")
		store.BeginScan(scanID)
		for i := 0; i < n; i++ {
			p := "f" + strconv.Itoa(i)
			store.ApplyProgress(scanID, belluscan.ProgressLine{SchemaVersion: 1, Type: "event",
				Event: &belluscan.ScanEventWire{Kind: belluscan.EventFile, Path: p}})
		}
		store.MarkScanEnded(scanID, belluscan.StatusFailed, "x")

		// Seqs start at 1; the ring retains the last MaxScanEvents.
		first := 1
		if n > belluscan.MaxScanEvents {
			first = n - belluscan.MaxScanEvents + 1
		}

		var header string
		var cursor uint64
		switch rapid.IntRange(0, 4).Draw(rt, "kind") {
		case 0:
			header = "0"
		case 1:
			cursor = uint64(rapid.IntRange(0, n+5).Draw(rt, "c"))
			header = strconv.FormatUint(cursor, 10)
		case 2:
			cursor = uint64(n + rapid.IntRange(1, 1000).Draw(rt, "beyond"))
			header = strconv.FormatUint(cursor, 10)
		case 3:
			header = rapid.SampledFrom([]string{"", "junk", "-1", "-5", "1.5", "abc12", "99999999999999999999999"}).Draw(rt, "bad")
			// Unparseable values, including overflow, mean cursor 0.
			cursor = 0
		default:
			cursor = uint64(rapid.IntRange(0, n).Draw(rt, "mid"))
			header = strconv.FormatUint(cursor, 10)
		}

		var want []uint64
		for s := first; s <= n; s++ {
			if uint64(s) > cursor {
				want = append(want, uint64(s))
			}
		}

		r := httptest.NewRequest("GET", Prefix+"/"+scanID+"/events", nil)
		if header != "" {
			r.Header.Set("Last-Event-ID", header)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		body := w.Body.String()

		var got []uint64
		for _, m := range sseEventID.FindAllStringSubmatch(body, -1) {
			v, _ := strconv.ParseUint(m[1], 10, 64)
			got = append(got, v)
		}
		if len(got) != len(want) {
			rt.Fatalf("n=%d header=%q: got %d ids, want %d", n, header, len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				rt.Fatalf("n=%d header=%q: id[%d]=%d want %d", n, header, i, got[i], want[i])
			}
		}
		if !strings.HasSuffix(body, "event: done\ndata: {\"status\":\"failed\"}\n\n") {
			rt.Fatalf("missing trailing done:\n%s", body[max(0, len(body)-120):])
		}
		store.DeleteScan(scanID)
	})
}
