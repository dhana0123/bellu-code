package session

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestAddAndListProjects(t *testing.T) {
	s, _, _ := newTestStore(t)
	ctx := context.Background()
	before, err := s.ListProjects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p, created, err := s.AddProject(ctx, "/work/shop/", "")
	if err != nil || !created || p.Root != "/work/shop" || p.Name != "shop" || p.ID != ProjectID("/work/shop") {
		t.Fatalf("add = %+v %v %v", p, created, err)
	}
	again, created, err := s.AddProject(ctx, "/work/shop", "other")
	if err != nil || created || again.ID != p.ID || again.Name != "shop" {
		t.Fatalf("re-add = %+v %v %v", again, created, err)
	}
	list, _ := s.ListProjects(ctx)
	if len(list) != len(before)+1 {
		t.Fatalf("list = %+v", list)
	}
	if got, err := s.GetProject(ctx, p.ID); err != nil || got.Root != "/work/shop" {
		t.Fatalf("get = %+v %v", got, err)
	}
	if _, err := s.GetProject(ctx, "prj_nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestMigration0017KeepsExistingProjects(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "bellu.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`DROP INDEX project_open_recent`,
		`ALTER TABLE project DROP COLUMN color`, `ALTER TABLE project DROP COLUMN last_used`, `ALTER TABLE project DROP COLUMN time_closed`,
		`DROP TABLE setup_state`, `DROP TABLE vuln_lookup_cache`, `DROP TABLE vuln_gap`,
		`ALTER TABLE message DROP COLUMN reasoning_effort`, `ALTER TABLE message DROP COLUMN notice`,
		`ALTER TABLE part DROP COLUMN secret`, `ALTER TABLE session_inbox DROP COLUMN reasoning_effort`,
		`ALTER TABLE session_inbox DROP COLUMN notice`,
		`INSERT INTO project (id, root, name, time_created) VALUES ('prj_old','/old','old',5)`,
		`INSERT INTO session (id,project_id,title,agent,time_created,time_updated) VALUES ('ses_old','prj_old','t','a',1,1)`,
		`DELETE FROM schema_version`, `INSERT INTO schema_version (version) VALUES (16)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	db.Close()
	if db, err = Open(ctx, path); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := NewStore(db, nil)
	p, err := s.GetProject(ctx, "prj_old")
	if err != nil || p.Color != "" || p.LastUsed != 0 || p.Root != "/old" {
		t.Fatalf("project = %+v %v", p, err)
	}
	all, err := s.ListAllSessions(ctx)
	if err != nil || len(all) != 1 || all[0].ID != "ses_old" {
		t.Fatalf("sessions = %+v %v", all, err)
	}
}

func TestUpdateProject(t *testing.T) {
	s, _, db := newTestStore(t)
	ctx := context.Background()
	name, color, root := "renamed", "blue", "/moved"
	if _, err := db.Exec(`INSERT INTO session (id,project_id,title,agent,time_created,time_updated,directory) VALUES
		('s_eq','prj_1','t','a',1,1,'/a'),('s_other','prj_1','t','a',1,1,'/elsewhere'),('s_none','prj_1','t','a',1,1,NULL)`); err != nil {
		t.Fatal(err)
	}
	p, err := s.UpdateProject(ctx, "prj_1", ProjectUpdate{Name: &name, Color: &color, Root: &root})
	if err != nil || p.Name != name || p.Color != color || p.Root != root {
		t.Fatalf("update = %+v %v", p, err)
	}
	for id, want := range map[string]string{"s_eq": "/moved", "s_other": "/elsewhere", "s_none": ""} {
		ses, err := s.GetSession(ctx, id)
		if err != nil || ses.Directory != want {
			t.Errorf("%s directory = %q %v, want %q", id, ses.Directory, err, want)
		}
	}
	// Only the name: root and directories stay.
	if p, err = s.UpdateProject(ctx, "prj_1", ProjectUpdate{Name: &color}); err != nil || p.Root != root || p.Name != color {
		t.Fatalf("name only = %+v %v", p, err)
	}
	other := "/b"
	if _, err := s.UpdateProject(ctx, "prj_1", ProjectUpdate{Root: &other}); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflict: %v", err)
	}
	if p, _ := s.GetProject(ctx, "prj_1"); p.Root != root {
		t.Fatalf("root changed after conflict: %+v", p)
	}
	if _, err := s.UpdateProject(ctx, "prj_nope", ProjectUpdate{Name: &name}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestCloseAndReopenProject(t *testing.T) {
	s, _, _ := newTestStore(t)
	ctx := context.Background()
	ses, err := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1", Directory: "/a/wt"})
	if err != nil || ses.Directory != "/a/wt" {
		t.Fatalf("create = %+v %v", ses, err)
	}
	if err := s.CloseProject(ctx, "prj_1"); err != nil {
		t.Fatal(err)
	}
	if err := s.CloseProject(ctx, "prj_1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second close: %v", err)
	}
	if _, err := s.GetProject(ctx, "prj_1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("closed get: %v", err)
	}
	if all, _ := s.ListAllSessions(ctx); len(all) != 0 {
		t.Fatalf("closed sessions listed: %+v", all)
	}
	if own, _ := s.ListSessions(ctx, "prj_1"); len(own) != 1 {
		t.Fatalf("ListSessions must still work: %+v", own)
	}
	p, created, err := s.AddProject(ctx, "/a", "")
	if err != nil || created || p.ID != "prj_1" {
		t.Fatalf("re-add = %+v %v %v", p, created, err)
	}
	if all, _ := s.ListAllSessions(ctx); len(all) != 1 {
		t.Fatalf("sessions after re-add: %+v", all)
	}
}

func TestTouchProjectAndCounts(t *testing.T) {
	s, _, _ := newTestStore(t)
	ctx := context.Background()
	s.now = func() time.Time { return time.UnixMilli(1000) }
	p, err := s.TouchProject(ctx, "prj_2")
	if err != nil || p.LastUsed != 1000 {
		t.Fatalf("touch = %+v %v", p, err)
	}
	list, _ := s.ListProjects(ctx)
	if list[0].ID != "prj_2" {
		t.Fatalf("order = %+v", list)
	}
	// A clock that stepped back still puts the project first.
	s.now = func() time.Time { return time.UnixMilli(500) }
	if p, err = s.TouchProject(ctx, "prj_1"); err != nil || p.LastUsed <= 1000 {
		t.Fatalf("touch back = %+v %v", p, err)
	}
	if _, err := s.TouchProject(ctx, "prj_nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	for _, id := range []string{"prj_1", "prj_1", "prj_2"} {
		if _, err := s.CreateSession(ctx, CreateSession{ProjectID: id}); err != nil {
			t.Fatal(err)
		}
	}
	counts, err := s.CountSessionsByProject(ctx)
	if err != nil || counts["prj_1"] != 2 || counts["prj_2"] != 1 {
		t.Fatalf("counts = %v %v", counts, err)
	}
}
