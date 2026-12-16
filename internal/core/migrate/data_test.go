package migrate_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/migrate"
	"github.com/dhana0123/bellu-code/internal/core/migrate/legacynames"
	"github.com/dhana0123/bellu-code/internal/core/session"
	_ "modernc.org/sqlite"
)

const legacySchema = `
CREATE TABLE project (id TEXT PRIMARY KEY, worktree TEXT NOT NULL, name TEXT, time_created INTEGER NOT NULL);
CREATE TABLE session_v2 (id TEXT PRIMARY KEY, project_id TEXT NOT NULL, parent_id TEXT, fork_session_id TEXT,
  slug TEXT NOT NULL, title TEXT, agent TEXT, model TEXT, cost REAL DEFAULT 0, tokens_input INTEGER DEFAULT 0,
  tokens_output INTEGER DEFAULT 0, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL);
CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT NOT NULL, type TEXT NOT NULL, seq INTEGER NOT NULL,
  time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL);
CREATE TABLE session_part (message_id TEXT NOT NULL, session_id TEXT NOT NULL, ordinal INTEGER NOT NULL, type TEXT NOT NULL,
  call_id TEXT, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL, PRIMARY KEY (message_id, ordinal));
CREATE TABLE credential (id TEXT PRIMARY KEY, integration_id TEXT, label TEXT NOT NULL, value TEXT NOT NULL,
  connector_id TEXT, method_id TEXT, active INTEGER, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL);
INSERT INTO project VALUES ('prj_1', '/work/app', 'App', 100);
INSERT INTO session_v2 (id, project_id, slug, title, agent, model, time_created, time_updated) VALUES
  ('ses_a', 'prj_1', 'a-slug', 'First', 'build', '{"id":"m1","providerID":"p1"}', 1000, 2000),
  ('ses_b', 'prj_1', 'b-slug', NULL, NULL, NULL, 1500, 1600);
INSERT INTO session_message VALUES
  ('msg_2', 'ses_a', 'assistant', 2, 1100, 1100, '{"agent":"build","model":{"id":"m1","providerID":"p1"},"time":{"completed":1200}}'),
  ('msg_1', 'ses_a', 'user', 1, 1050, 1050, '{"text":"it''s a question"}'),
  ('msg_s', 'ses_a', 'shell', 3, 1300, 1300, '{}');
INSERT INTO session_part VALUES
  ('msg_2', 'ses_a', 0, 'text', NULL, 1100, 1100, '{"type":"text","text":"answer"}'),
  ('msg_2', 'ses_a', 1, 'tool', 'call1', 1100, 1100,
   '{"type":"tool","id":"call1","name":"read","state":{"status":"completed","input":{"p":1},"content":[{"type":"text","text":"out"}]},"time":{"created":1,"ran":2,"completed":3}}');
INSERT INTO credential VALUES
  ('c1', 'anthropic', 'old', '{"type":"key","key":"sk-old"}', NULL, NULL, 0, 10, 10),
  ('c2', 'anthropic', 'act', '{"type":"key","key":"sk-active"}', NULL, NULL, 1, 5, 5),
  ('c3', 'github', 'gh', '{"type":"oauth","methodID":"m","access":"a","refresh":"r","expires":99}', NULL, NULL, 1, 5, 5),
  ('c4', 'ext', 'x', '{"type":"external","methodID":"m"}', NULL, NULL, 1, 5, 5);
`

func makeLegacy(t *testing.T, home string) string {
	t.Helper()
	dir := filepath.Join(home, legacynames.GlobalDataDirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, legacynames.LegacyDatabaseName)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(legacySchema); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMigrateGlobalDataImportsSessionsAndCredentials(t *testing.T) {
	home, state := t.TempDir(), t.TempDir()
	legacy := makeLegacy(t, home)
	before, _ := os.Stat(legacy)

	out := migrate.MigrateGlobalData(context.Background(), home, migrate.Options{StateDir: state})
	if out.Status != migrate.StatusMigrated {
		t.Fatalf("status %v err %v", out.Status, out.Err)
	}
	if out.Sessions != 2 || out.Messages != 2 || out.Parts != 3 || out.SkippedMessage != 1 || out.Credentials != 2 {
		t.Fatalf("counts %+v", out)
	}
	target := filepath.Join(home, legacynames.BelluGlobalDirName)
	db, err := session.Open(context.Background(), filepath.Join(target, migrate.DatabaseFileName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := session.NewStore(db, nil)
	list, err := store.ListSessions(context.Background(), "prj_1")
	if err != nil || len(list) != 2 {
		t.Fatalf("sessions %v %v", list, err)
	}
	a, _ := store.GetSession(context.Background(), "ses_a")
	b, _ := store.GetSession(context.Background(), "ses_b")
	if a.Title != "First" || b.Title != "b-slug" || a.Model == nil || a.Model.ProviderID != "p1" {
		t.Fatalf("sessions %+v %+v", a, b)
	}
	msgs, err := store.Messages(context.Background(), "ses_a")
	if err != nil || len(msgs) != 2 {
		t.Fatalf("messages %v %v", msgs, err)
	}
	if msgs[0].Message.ID != "msg_1" || msgs[1].Message.ID != "msg_2" || len(msgs[1].Parts) != 2 ||
		msgs[1].Parts[1].CallID != "call1" || string(msgs[0].Parts[0].Data) != `{"text":"it's a question"}` {
		t.Fatalf("messages %+v", msgs)
	}
	cs := credential.Open(target)
	c, ok, _ := cs.Get("anthropic")
	if !ok || c.Key.Reveal() != "sk-active" {
		t.Fatalf("anthropic %+v", c)
	}
	if g, ok, _ := cs.Get("github"); !ok || g.Type != credential.TypeOAuth || g.Expires != 99 {
		t.Fatalf("github %+v", g)
	}
	if cs.HasCredentials("ext") {
		t.Fatal("external credential imported")
	}
	after, _ := os.Stat(legacy)
	if !after.ModTime().Equal(before.ModTime()) || after.Size() != before.Size() {
		t.Fatal("legacy database changed")
	}

	again := migrate.MigrateGlobalData(context.Background(), home, migrate.Options{StateDir: state})
	if again.Status != migrate.StatusAlreadyDone {
		t.Fatalf("second run %v", again.Status)
	}
}

func TestMigrateGlobalDataFailureLeavesNothing(t *testing.T) {
	home, state := t.TempDir(), t.TempDir()
	makeLegacy(t, home)
	target := filepath.Join(home, legacynames.BelluGlobalDirName)
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, credential.FileName), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := migrate.MigrateGlobalData(context.Background(), home, migrate.Options{StateDir: state})
	if out.Status != migrate.StatusFailed || out.Err == nil {
		t.Fatalf("status %v", out.Status)
	}
	if _, err := os.Stat(filepath.Join(target, migrate.DatabaseFileName)); err == nil {
		t.Fatal("bellu.db left behind")
	}
	if b, _ := os.ReadFile(filepath.Join(target, credential.FileName)); string(b) != "{broken" {
		t.Fatalf("credentials changed: %s", b)
	}
	if retry := migrate.MigrateGlobalData(context.Background(), home, migrate.Options{StateDir: state}); retry.Status != migrate.StatusFailed {
		t.Fatal("failure wrote a done-marker")
	}
}

func TestMigrateGlobalDataNoLegacy(t *testing.T) {
	out := migrate.MigrateGlobalData(context.Background(), t.TempDir(), migrate.Options{StateDir: t.TempDir()})
	if out.Status != migrate.StatusNoLegacy {
		t.Fatalf("status %v", out.Status)
	}
}
