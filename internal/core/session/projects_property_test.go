package session

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"pgregory.net/rapid"
)

func openPropStore(t *testing.T, rt *rapid.T) (*Store, *sql.DB) {
	db, err := Open(context.Background(), filepath.Join(t.TempDir(), "bellu.db"))
	if err != nil {
		rt.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return NewStore(db, nil), db
}

var rootGen = rapid.StringMatching(`/[a-z]{1,6}(/[a-z]{1,6}){0,2}(/|/\.)?`)

// Property 1: Adding a folder is idempotent and path-derived.
//
// **Validates: Requirements 7.9, 12.4**
func TestPropertyAddProjectIdempotent(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		s, _ := openPropStore(t, rt)
		ctx := context.Background()
		root := rootGen.Draw(rt, "root")
		if ProjectID(root) != ProjectID(filepath.Clean(root)) {
			rt.Fatalf("ProjectID differs for %q and its clean form", root)
		}
		before, _ := s.ListProjects(ctx)
		var id string
		n := rapid.IntRange(1, 5).Draw(rt, "n")
		for i := 0; i < n; i++ {
			p, created, err := s.AddProject(ctx, root, rapid.StringMatching(`[a-z]{0,5}`).Draw(rt, "name"))
			if err != nil {
				rt.Fatal(err)
			}
			if created != (i == 0) {
				rt.Fatalf("call %d created = %v", i, created)
			}
			if i == 0 {
				id = p.ID
			}
			if p.ID != id || p.ID != ProjectID(filepath.Clean(root)) {
				rt.Fatalf("id = %q, first %q", p.ID, id)
			}
		}
		after, _ := s.ListProjects(ctx)
		if len(after) != len(before)+1 {
			rt.Fatalf("rows %d -> %d", len(before), len(after))
		}
	})
}

// seedProjects inserts n projects and returns their ids.
func seedProjects(rt *rapid.T, db *sql.DB, n int) []string {
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("prj_%d", i)
		created := rapid.Int64Range(1, 6).Draw(rt, "created")
		used := rapid.Int64Range(0, 4).Draw(rt, "used")
		if _, err := db.Exec(`INSERT INTO project (id, root, name, time_created, last_used) VALUES (?,?,?,?,?)`,
			ids[i], fmt.Sprintf("/p%d", i), "p", created, used); err != nil {
			rt.Fatal(err)
		}
	}
	return ids
}

// Property 3: Listing all sessions hides closed projects and orders newest first.
//
// **Validates: Requirements 1.5, 12.1**
func TestPropertyListAllSessionsHidesClosed(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		s, db := openPropStore(t, rt)
		ctx := context.Background()
		ids := seedProjects(rt, db, rapid.IntRange(1, 4).Draw(rt, "projects"))
		closed := map[string]bool{}
		for _, id := range ids {
			if rapid.Bool().Draw(rt, "closed") {
				if err := s.CloseProject(ctx, id); err != nil {
					rt.Fatal(err)
				}
				closed[id] = true
			}
		}
		type row struct {
			id      string
			updated int64
		}
		var want []row
		for i := 0; i < rapid.IntRange(0, 10).Draw(rt, "sessions"); i++ {
			pid := rapid.SampledFrom(ids).Draw(rt, "project")
			sid := fmt.Sprintf("ses_%02d", i)
			up := rapid.Int64Range(1, 5).Draw(rt, "updated")
			if _, err := db.Exec(`INSERT INTO session (id,project_id,title,agent,time_created,time_updated) VALUES (?,?,?,?,?,?)`,
				sid, pid, "t", "a", 1, up); err != nil {
				rt.Fatal(err)
			}
			if !closed[pid] {
				want = append(want, row{sid, up})
			}
		}
		sort.Slice(want, func(i, j int) bool {
			if want[i].updated != want[j].updated {
				return want[i].updated > want[j].updated
			}
			return want[i].id > want[j].id
		})
		got, err := s.ListAllSessions(ctx)
		if err != nil {
			rt.Fatal(err)
		}
		if len(got) != len(want) {
			rt.Fatalf("got %d sessions, want %d", len(got), len(want))
		}
		for i := range got {
			if got[i].ID != want[i].id {
				rt.Fatalf("position %d = %s, want %s", i, got[i].ID, want[i].id)
			}
		}
	})
}

// Property 4: Project list order and recency.
//
// **Validates: Requirements 2.2, 15.1, 15.4**
func TestPropertyProjectListOrderAndRecency(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		s, db := openPropStore(t, rt)
		ctx := context.Background()
		ids := seedProjects(rt, db, rapid.IntRange(1, 6).Draw(rt, "projects"))
		list, err := s.ListProjects(ctx)
		if err != nil {
			rt.Fatal(err)
		}
		for i := 1; i < len(list); i++ {
			a, b := list[i-1], list[i]
			ok := a.LastUsed > b.LastUsed ||
				a.LastUsed == b.LastUsed && (a.TimeCreated > b.TimeCreated ||
					a.TimeCreated == b.TimeCreated && a.ID < b.ID)
			if !ok {
				rt.Fatalf("order violated: %+v before %+v", a, b)
			}
		}
		// Touching always puts the project first, whatever the clock says.
		pick := rapid.SampledFrom(ids).Draw(rt, "touched")
		now := rapid.Int64Range(0, 8).Draw(rt, "now")
		s.now = func() time.Time { return time.UnixMilli(now) }
		var maxBefore int64
		for _, p := range list {
			maxBefore = max(maxBefore, p.LastUsed)
		}
		p, err := s.TouchProject(ctx, pick)
		if err != nil {
			rt.Fatal(err)
		}
		if p.LastUsed < maxBefore {
			rt.Fatalf("last_used %d below %d", p.LastUsed, maxBefore)
		}
		list, _ = s.ListProjects(ctx)
		if list[0].ID != pick && list[0].LastUsed == p.LastUsed {
			rt.Fatalf("touched %s is not first: %+v", pick, list[0])
		}
		if list[0].ID != pick {
			rt.Fatalf("touched %s is not first: %+v", pick, list)
		}
	})
}

// Property 6: Close and re-add round trip.
//
// **Validates: Requirements 12.1, 12.4**
func TestPropertyCloseReaddRoundTrip(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		s, _ := openPropStore(t, rt)
		ctx := context.Background()
		root := rootGen.Draw(rt, "root")
		p, _, err := s.AddProject(ctx, root, "")
		if err != nil {
			rt.Fatal(err)
		}
		var ids []string
		for i := 0; i < rapid.IntRange(0, 4).Draw(rt, "sessions"); i++ {
			ses, err := s.CreateSession(ctx, CreateSession{ProjectID: p.ID})
			if err != nil {
				rt.Fatal(err)
			}
			ids = append(ids, ses.ID)
		}
		listed := func() []string {
			all, err := s.ListAllSessions(ctx)
			if err != nil {
				rt.Fatal(err)
			}
			out := []string{}
			for _, x := range all {
				out = append(out, x.ID)
			}
			sort.Strings(out)
			return out
		}
		sort.Strings(ids)
		if fmt.Sprint(listed()) != fmt.Sprint(ids) && len(ids) > 0 {
			rt.Fatalf("before close: %v want %v", listed(), ids)
		}
		if err := s.CloseProject(ctx, p.ID); err != nil {
			rt.Fatal(err)
		}
		if l, _ := s.ListProjects(ctx); len(l) != 0 && l[0].ID == p.ID {
			rt.Fatalf("closed project listed")
		}
		for _, x := range listed() {
			for _, id := range ids {
				if x == id {
					rt.Fatalf("closed session %s listed", id)
				}
			}
		}
		again, created, err := s.AddProject(ctx, root, "")
		if err != nil || created || again.ID != p.ID {
			rt.Fatalf("re-add = %+v %v %v", again, created, err)
		}
		found := false
		l, _ := s.ListProjects(ctx)
		for _, x := range l {
			found = found || x.ID == p.ID
		}
		if !found {
			rt.Fatalf("re-added project not listed")
		}
		if got := listed(); len(ids) > 0 && fmt.Sprint(got) != fmt.Sprint(ids) {
			rt.Fatalf("after re-add: %v want %v", got, ids)
		}
	})
}

// Property 10: Locating a project rewrites matching session directories.
//
// **Validates: Requirements 11.8**
func TestPropertyUpdateRootRewritesDirectories(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		s, db := openPropStore(t, rt)
		ctx := context.Background()
		p, _, err := s.AddProject(ctx, "/old/root", "")
		if err != nil {
			rt.Fatal(err)
		}
		dirs := map[string]string{}
		for i := 0; i < rapid.IntRange(0, 8).Draw(rt, "sessions"); i++ {
			dir := rapid.SampledFrom([]string{"", "/old/root", "/old/root/wt", "/elsewhere"}).Draw(rt, "dir")
			id := fmt.Sprintf("ses_%d", i)
			if _, err := db.Exec(`INSERT INTO session (id,project_id,title,agent,time_created,time_updated,directory) VALUES (?,?,?,?,?,?,?)`,
				id, p.ID, "t", "a", 1, 1, nullStr(dir)); err != nil {
				rt.Fatal(err)
			}
			dirs[id] = dir
		}
		newRoot := rapid.SampledFrom([]string{"/new/root", "/elsewhere", "/old/root/"}).Draw(rt, "newRoot")
		up, err := s.UpdateProject(ctx, p.ID, ProjectUpdate{Root: &newRoot})
		if err != nil {
			rt.Fatal(err)
		}
		for id, old := range dirs {
			want := old
			if old == "/old/root" {
				want = up.Root
			}
			got, err := s.GetSession(ctx, id)
			if err != nil || got.Directory != want {
				rt.Fatalf("%s directory = %q (%v), want %q", id, got.Directory, err, want)
			}
		}
	})
}
