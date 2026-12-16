package belluscan

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/dhana0123/bellu-code/internal/store/sqlite"
	sqlitemigrations "github.com/dhana0123/bellu-code/migrations/sqlite"
)

func openDB(t *testing.T, dir string, migrations fs.FS) *sqlite.Store {
	t.Helper()
	db, err := sqlite.Open(context.Background(), dir, "ws1", sqlite.Options{Migrations: migrations})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestRootStoreAddRemovePersist(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db := openDB(t, dir, sqlitemigrations.FS)
	env := t.TempDir()
	s, err := OpenScanRootStore(ctx, db, []string{env, env})
	if err != nil {
		t.Fatal(err)
	}
	var events []Event
	cancel := s.Subscribe(func(e Event) { events = append(events, e) })

	a, b := t.TempDir(), t.TempDir()
	if _, isNew, err := s.Add(ctx, a, SourceAPI); err != nil || !isNew {
		t.Fatalf("add: %v %v", isNew, err)
	}
	if _, isNew, _ := s.Add(ctx, a+"/", SourceAPI); isNew { // same path, cleaned
		t.Fatal("duplicate add reported new")
	}
	if _, _, err := s.Add(ctx, b, ""); err != nil {
		t.Fatal(err)
	}
	want := []string{env, a, b}
	sortStrings(want)
	if got := s.Roots(); !reflect.DeepEqual(got, want) {
		t.Fatalf("roots %v want %v", got, want)
	}
	if len(events) != 2 || events[0].Kind != EventAdded {
		t.Fatalf("events %+v", events)
	}

	// Remove at runtime; env roots stay.
	if ok, err := s.Remove(ctx, a); err != nil || !ok {
		t.Fatalf("remove: %v %v", ok, err)
	}
	if ok, _ := s.Remove(ctx, a); ok {
		t.Fatal("second remove succeeded")
	}
	if _, err := s.Remove(ctx, env); !errors.Is(err, ErrEnvRoot) {
		t.Fatalf("env remove: %v", err)
	}
	if events[len(events)-1].Kind != EventRemoved {
		t.Fatalf("events %+v", events)
	}
	cancel()
	_, _, _ = s.Add(ctx, t.TempDir(), SourceUser)
	if len(events) != 3 {
		t.Fatal("cancelled subscriber still notified")
	}

	// Persisted across a restart (Req 33.10).
	s2, err := OpenScanRootStore(ctx, db, []string{env})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := s2.Roots(), s.Roots(); !reflect.DeepEqual(got, want) {
		t.Fatalf("reload %v want %v", got, want)
	}
	if r, ok := s2.Get(b); !ok || r.Source != SourceAPI || r.Status != StatusNever {
		t.Fatalf("root b: %+v", r)
	}
}

func TestRootStoreRunStateAndDigest(t *testing.T) {
	ctx := context.Background()
	db := openDB(t, t.TempDir(), sqlitemigrations.FS)
	s, _ := OpenScanRootStore(ctx, db, nil)
	root := t.TempDir()
	if _, _, err := s.Add(ctx, root, SourceAPI); err != nil {
		t.Fatal(err)
	}
	start := time.Now().UTC().Truncate(time.Second)
	end := start.Add(3 * time.Second)
	rep := loadReport(t, "full_report.json")
	sum := Summarize(rep)
	if sum.DataSource != "osv" || sum.UnresolvedPurls != 2 || sum.Severity["high"] != 4 {
		t.Fatalf("summary %+v", sum)
	}
	rep.Warn("egress not enforced")
	if w := Summarize(rep).Warnings; len(w) == 0 || w[0] != "egress not enforced" {
		t.Fatalf("summary warnings %v", w)
	}
	if err := s.SetRun(ctx, root, RunUpdate{Status: StatusRunning, ScanID: "s1", StartedAt: &start}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRun(ctx, root, RunUpdate{Status: StatusSucceeded, ScanID: "s1", StartedAt: &start, EndedAt: &end, Digest: "sha256:aa", Summary: &sum}); err != nil {
		t.Fatal(err)
	}
	// A later failure keeps the digest of the last success (Req 33.6).
	if err := s.SetRun(ctx, root, RunUpdate{Status: StatusFailed, ScanID: "s2", EndedAt: &end, Error: "timeout"}); err != nil {
		t.Fatal(err)
	}
	reopened, _ := OpenScanRootStore(ctx, db, nil)
	r, _ := reopened.Get(root)
	if r.Status != StatusFailed || r.Digest != "sha256:aa" || r.Error != "timeout" || r.ScanID != "s2" || r.EndedAt == nil || !r.EndedAt.Equal(end) {
		t.Fatalf("%+v", r)
	}
	if !strings.Contains(string(r.Report), `"data_source":"osv"`) {
		t.Fatalf("report %s", r.Report)
	}
	if err := s.SetRun(ctx, root, RunUpdate{Status: "bogus"}); err == nil {
		t.Fatal("bad status accepted")
	}
	if err := s.SetRun(ctx, filepath.Join(root, "other"), RunUpdate{Status: StatusQueued}); err == nil {
		t.Fatal("unknown root accepted")
	}
	// A root removed while its scan ran is not recreated.
	if _, err := s.Remove(ctx, root); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRun(ctx, root, RunUpdate{Status: StatusSucceeded}); err == nil {
		t.Fatal("SetRun on removed root succeeded")
	}
	if _, ok := s.Get(root); ok {
		t.Fatal("removed root back")
	}
}

// Migration 0007 adds scan_root to a database at version 6 and keeps its data.
func TestMigration0007FromVersion6(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	old := fstest.MapFS{}
	entries, _ := fs.ReadDir(sqlitemigrations.FS, ".")
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sql") && e.Name()[:4] <= "0006" {
			b, _ := fs.ReadFile(sqlitemigrations.FS, e.Name())
			old[e.Name()] = &fstest.MapFile{Data: b}
		}
	}
	db, err := sqlite.Open(ctx, dir, "ws1", sqlite.Options{Migrations: old})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB().Exec(`INSERT INTO scan_job(id, workspace_id, kind, target_type, target_id, status, queued_at)
		VALUES('j1','ws1','code','repository','r1','queued','2024-01-01')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	db = openDB(t, dir, sqlitemigrations.FS)
	if v, err := db.Version(ctx); err != nil || v < 7 {
		t.Fatalf("version %d %v", v, err)
	}
	var n int
	if err := db.DB().QueryRow(`SELECT count(*) FROM scan_job WHERE id='j1'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("scan_job lost: %d %v", n, err)
	}
	if _, err := db.DB().Exec(`INSERT INTO scan_root(workspace_id, path, added_at) VALUES('ws1','/a','2024-01-01')`); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := db.DB().QueryRow(`SELECT last_status FROM scan_root`).Scan(&status); err != nil || status != "never" {
		t.Fatalf("default status %q %v", status, err)
	}
	if _, err := db.DB().Exec(`INSERT INTO scan_root(workspace_id, path, added_at, last_status) VALUES('ws1','/b','x','weird')`); err == nil {
		t.Fatal("CHECK on last_status not enforced")
	}
}

func TestContentDigest(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := mkWrite(p, body); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "one")
	write("node_modules/x/y.js", "noise")
	d1, err := ContentDigest(ctx, root, 0)
	if err != nil {
		t.Fatal(err)
	}
	write("node_modules/x/z.js", "more noise")
	write(".git/HEAD", "ref")
	if d2, _ := ContentDigest(ctx, root, 0); d2 != d1 {
		t.Fatal("noise directories changed the digest")
	}
	write("b.txt", "two")
	d3, _ := ContentDigest(ctx, root, 0)
	if d3 == d1 {
		t.Fatal("new file did not change the digest")
	}
	if d4, _ := ContentDigest(ctx, root, 0); d4 != d3 {
		t.Fatal("digest not deterministic")
	}
	// The cap still yields a stable digest.
	c1, _ := ContentDigest(ctx, root, 1)
	c2, _ := ContentDigest(ctx, root, 1)
	if c1 != c2 || c1 == d3 {
		t.Fatalf("capped digest %q %q", c1, c2)
	}
}

func sortStrings(s []string) { sort.Strings(s) }

func mkWrite(p, body string) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(body), 0o644)
}

func TestRootStoreAutoScan(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db := openDB(t, dir, sqlitemigrations.FS)
	p := t.TempDir()
	s, err := OpenScanRootStore(ctx, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	r, _, err := s.Add(ctx, p, SourceUser)
	if err != nil || !r.AutoScan {
		t.Fatalf("default AutoScan: %+v %v", r, err)
	}
	var events []Event
	s.Subscribe(func(e Event) { events = append(events, e) })
	if err := s.SetAutoScan(ctx, p, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(p); got.AutoScan {
		t.Fatal("cache not updated")
	}
	if len(events) != 1 || events[0].Kind != EventUpdated || events[0].Root.AutoScan {
		t.Fatalf("events %+v", events)
	}
	if err := s.SetAutoScan(ctx, filepath.Join(p, "missing"), true); err == nil {
		t.Fatal("unknown path accepted")
	}
	s2, err := OpenScanRootStore(ctx, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := s2.Get(p); got.AutoScan {
		t.Fatal("false not persisted")
	}
	if err := s2.SetAutoScan(ctx, p, true); err != nil {
		t.Fatal(err)
	}
	s3, _ := OpenScanRootStore(ctx, db, nil)
	if got, _ := s3.Get(p); !got.AutoScan {
		t.Fatal("true not persisted")
	}
}
