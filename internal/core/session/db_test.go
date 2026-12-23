package session

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenPragmasAndSchema(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "bellu.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var mode string
	db.QueryRow(`PRAGMA journal_mode`).Scan(&mode)
	if mode != "wal" {
		t.Errorf("journal_mode = %q", mode)
	}
	var sync, fk int
	db.QueryRow(`PRAGMA synchronous`).Scan(&sync)
	db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk)
	if sync != 2 || fk != 1 {
		t.Errorf("synchronous=%d foreign_keys=%d", sync, fk)
	}
	for _, tbl := range []string{"project", "session", "message", "part", "schema_version", "permission_rule", "app_setting"} {
		var n int
		db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name=?`, tbl).Scan(&n)
		if n != 1 {
			t.Errorf("table %s missing", tbl)
		}
	}
	latest := latestVersion(t)
	if v, _ := schemaVersion(ctx, db); v != latest {
		t.Errorf("version = %d, want %d", v, latest)
	}
	// Re-running is a no-op.
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if v, _ := schemaVersion(ctx, db); v != latest {
		t.Errorf("version after rerun = %d", v)
	}
}

func latestVersion(t *testing.T) int {
	t.Helper()
	migs, err := loadMigrations()
	if err != nil || len(migs) == 0 {
		t.Fatalf("migrations: %v", err)
	}
	return migs[len(migs)-1].version
}

// An existing database at version 1 gets the later migrations on open and
// keeps its data.
func TestMigrateUpgradesExistingDatabase(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "bellu.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO project (id, root, name, time_created) VALUES ('prj_1','/a','a',1)`,
		`DROP TABLE permission_rule`, `DROP TABLE app_setting`,
		`ALTER TABLE message DROP COLUMN snapshot_start`, `ALTER TABLE message DROP COLUMN snapshot_end`,
		`ALTER TABLE message DROP COLUMN changed_files`,
		`DROP TABLE session_inbox`, `ALTER TABLE message DROP COLUMN synthetic`,
		`DROP TABLE session_claim`,
		`ALTER TABLE message DROP COLUMN tokens_cache_read`, `ALTER TABLE message DROP COLUMN tokens_cache_write`,
		`ALTER TABLE message DROP COLUMN cost`,
		`ALTER TABLE session DROP COLUMN tokens_cache_read`, `ALTER TABLE session DROP COLUMN tokens_cache_write`,
		`DROP TABLE instruction_update`, `DROP TABLE session_instruction`, `DROP TABLE instruction_blob`,
		`ALTER TABLE session DROP COLUMN title_auto`,
		`ALTER TABLE session DROP COLUMN directory`,
		`DROP TABLE schedule`, `DROP TABLE artifact`, `DROP TABLE background_child`,
		`DROP TABLE message_feedback`,
		`ALTER TABLE message DROP COLUMN tokens_reasoning`,
		`DROP INDEX project_open_recent`, `ALTER TABLE project DROP COLUMN color`,
		`ALTER TABLE project DROP COLUMN last_used`, `ALTER TABLE project DROP COLUMN time_closed`,
		`DROP TABLE setup_state`, `DROP TABLE vuln_lookup_cache`, `DROP TABLE vuln_gap`,
		`ALTER TABLE message DROP COLUMN reasoning_effort`, `ALTER TABLE message DROP COLUMN notice`,
		`ALTER TABLE part DROP COLUMN secret`,
		`INSERT INTO session (id,project_id,title,agent,time_created,time_updated) VALUES ('ses_old','prj_1','New session – 2024-01-02T03:04:05Z','a',1,1)`,
		`INSERT INTO session (id,project_id,parent_id,title,agent,time_created,time_updated) VALUES ('ses_kid','prj_1','ses_old','New session – 2024-01-02T03:04:05Z','a',1,1)`,
		`INSERT INTO session (id,project_id,title,agent,time_created,time_updated) VALUES ('ses_named','prj_1','Named','a',1,1)`,
		`DELETE FROM schema_version`, `INSERT INTO schema_version (version) VALUES (1)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	db.Close()
	db, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if v, _ := schemaVersion(ctx, db); v != latestVersion(t) {
		t.Fatalf("version = %d", v)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM project`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("project rows = %d %v", n, err)
	}
	if _, err := db.Exec(`INSERT INTO permission_rule (id, project_id, tool, pattern, time_created, time_updated) VALUES ('prl_1','prj_1','read','*',1,1)`); err != nil {
		t.Fatalf("new table: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO session (id,project_id,title,agent,time_created,time_updated) VALUES ('ses_1','prj_1','t','a',1,1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO session_claim (session_id, instance, heartbeat) VALUES ('ses_1','ins_1',1)`); err != nil {
		t.Fatalf("claim table: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO session_instruction (session_id, initial, current) VALUES ('ses_1','[]','[]')`); err != nil {
		t.Fatalf("instruction table: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO message (id,session_id,seq,role,time_created) VALUES ('msg_1','ses_1',1,'assistant',1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO message_feedback (message_id, session_id, value, time_updated) VALUES ('msg_1','ses_1','good',1)`); err != nil {
		t.Fatalf("feedback table: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO message_feedback (message_id, session_id, value, time_updated) VALUES ('msg_1','ses_1','meh',1)`); err == nil {
		t.Error("feedback value check not enforced")
	}
	// 0016 adds the reasoning token count and the inbox refs.
	for _, c := range [][2]string{{"message", "tokens_reasoning"}, {"session_inbox", "refs"}} {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info(?) WHERE name = ?`, c[0], c[1]).Scan(&n); err != nil || n != 1 {
			t.Errorf("column %s.%s missing: %d %v", c[0], c[1], n, err)
		}
	}
	// 0008 marks only top-level sessions with the default title automatic.
	for id, want := range map[string]int{"ses_old": 1, "ses_kid": 0, "ses_named": 0, "ses_1": 0} {
		var auto int
		if err := db.QueryRow(`SELECT title_auto FROM session WHERE id = ?`, id).Scan(&auto); err != nil || auto != want {
			t.Errorf("%s title_auto = %d %v, want %d", id, auto, err, want)
		}
	}
}

func TestForeignKeyCascadeAndTitleCheck(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "bellu.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.Exec(`INSERT INTO project VALUES ('prj_1','/r','r',1)`)
	if _, err := db.Exec(`INSERT INTO session (id,project_id,title,agent,time_created,time_updated) VALUES ('s','prj_1','','a',1,1)`); err == nil {
		t.Error("empty title accepted")
	}
	if _, err := db.Exec(`INSERT INTO session (id,project_id,title,agent,time_created,time_updated) VALUES ('s','nope','t','a',1,1)`); err == nil {
		t.Error("foreign key not enforced")
	}
	db.Exec(`INSERT INTO session (id,project_id,title,agent,time_created,time_updated) VALUES ('s','prj_1','t','a',1,1)`)
	db.Exec(`DELETE FROM project WHERE id='prj_1'`)
	var n int
	db.QueryRow(`SELECT count(*) FROM session`).Scan(&n)
	if n != 0 {
		t.Error("cascade did not delete session")
	}
}

func TestIDs(t *testing.T) {
	a := newID(PrefixSession, time.UnixMilli(1_700_000_000_000))
	b := newID(PrefixSession, time.UnixMilli(1_700_000_000_001))
	if !strings.HasPrefix(a, "ses_") || len(a) != 4+26 {
		t.Fatalf("bad id %q", a)
	}
	if !(a < b) {
		t.Errorf("not sortable: %s %s", a, b)
	}
	if NewMessageID()[:4] != "msg_" || NewPartID()[:4] != "prt_" {
		t.Error("prefixes")
	}
	if NewSessionID() == NewSessionID() {
		t.Error("ids collide")
	}
}

func TestDefaultTitle(t *testing.T) {
	got := DefaultTitle(time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC))
	if got != "New session – 2025-01-02T03:04:05Z" {
		t.Errorf("got %q", got)
	}
}
