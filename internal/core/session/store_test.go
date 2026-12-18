package session

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/event"
)

func newTestStore(t *testing.T) (*Store, *event.Bus, *sql.DB) {
	t.Helper()
	db, err := Open(context.Background(), filepath.Join(t.TempDir(), "bellu.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`INSERT INTO project (id, root, name, time_created) VALUES ('prj_1','/a','a',1),('prj_2','/b','b',1)`); err != nil {
		t.Fatal(err)
	}
	bus := event.New()
	return NewStore(db, bus), bus, db
}

func types(bus *event.Bus) []string {
	var out []string
	for _, e := range bus.Snapshot() {
		out = append(out, e.Type)
	}
	return out
}

func TestSessionLifecycleAndEvents(t *testing.T) {
	ctx := context.Background()
	s, bus, _ := newTestStore(t)

	a, err := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(a.Title, "New session \u2013 ") || a.TimeCreated != a.TimeUpdated {
		t.Fatalf("bad create: %+v", a)
	}
	title := "  hello  "
	b, _ := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1", Title: &title})
	if b.Title != "hello" {
		t.Fatalf("title = %q", b.Title)
	}
	if _, err := s.CreateSession(ctx, CreateSession{ProjectID: "prj_2"}); err != nil {
		t.Fatal(err)
	}
	blank := "   "
	if _, err := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1", Title: &blank}); !errors.Is(err, ErrInvalidTitle) {
		t.Fatalf("blank title err = %v", err)
	}
	if _, err := s.CreateSession(ctx, CreateSession{ProjectID: "nope"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown project err = %v", err)
	}

	r, err := s.RenameSession(ctx, a.ID, "renamed")
	if err != nil || r.Title != "renamed" || r.Agent != a.Agent {
		t.Fatalf("rename: %+v %v", r, err)
	}
	if _, err := s.RenameSession(ctx, a.ID, strings.Repeat("x", 257)); !errors.Is(err, ErrInvalidTitle) {
		t.Fatalf("long title err = %v", err)
	}
	if _, err := s.RenameSession(ctx, "ses_missing", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rename missing err = %v", err)
	}

	list, _ := s.ListSessions(ctx, "prj_1")
	if len(list) != 2 {
		t.Fatalf("list = %d", len(list))
	}
	for i := 1; i < len(list); i++ {
		p, q := list[i-1], list[i]
		if p.TimeUpdated < q.TimeUpdated || (p.TimeUpdated == q.TimeUpdated && p.ID < q.ID) {
			t.Fatalf("list order wrong")
		}
	}
	if l, _ := s.ListSessions(ctx, "empty"); l == nil || len(l) != 0 {
		t.Fatalf("empty list = %#v", l)
	}

	before := len(bus.Snapshot())
	if err := s.DeleteSession(ctx, "ses_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing err = %v", err)
	}
	if len(bus.Snapshot()) != before {
		t.Fatal("event published on failed delete")
	}
	if err := s.DeleteSession(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetSession(ctx, a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get after delete err = %v", err)
	}
	got := types(bus)
	want := []string{event.TypeSessionCreated, event.TypeSessionCreated, event.TypeSessionCreated,
		event.TypeSessionUpdated, event.TypeSessionDeleted}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("events = %v", got)
	}
}

func seed(t *testing.T, s *Store, sid string) []string {
	t.Helper()
	ctx := context.Background()
	var ids []string
	for i, role := range []string{RoleUser, RoleAssistant, RoleUser, RoleAssistant} {
		m := Message{ID: NewMessageID(), SessionID: sid, Role: role}
		if role == RoleAssistant {
			m.Outcome = OutcomeCompleted
		}
		if err := s.AppendMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
		for j := 0; j < 2; j++ {
			p := Part{ID: NewPartID(), MessageID: m.ID, Type: PartText, Data: json.RawMessage(`{"text":"t"}`)}
			if err := s.UpsertPart(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
		_ = i
		ids = append(ids, m.ID)
	}
	return ids
}

func TestMessagesPartsForkRevert(t *testing.T) {
	ctx := context.Background()
	s, bus, _ := newTestStore(t)
	a, _ := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1"})
	ids := seed(t, s, a.ID)

	msgs, err := s.Messages(ctx, a.ID)
	if err != nil || len(msgs) != 4 {
		t.Fatalf("messages: %d %v", len(msgs), err)
	}
	for i, m := range msgs {
		if m.Message.ID != ids[i] || m.Message.Seq != int64(i+1) || len(m.Parts) != 2 ||
			m.Parts[0].Ordinal != 0 || m.Parts[1].Ordinal != 1 || m.Parts[0].SessionID != a.ID {
			t.Fatalf("message %d wrong: %+v", i, m)
		}
	}

	// Upsert updates in place.
	p := msgs[0].Parts[0]
	p.Data = json.RawMessage(`{"text":"changed"}`)
	if err := s.UpsertPart(ctx, p); err != nil {
		t.Fatal(err)
	}
	msgs, _ = s.Messages(ctx, a.ID)
	if len(msgs[0].Parts) != 2 || string(msgs[0].Parts[0].Data) != `{"text":"changed"}` {
		t.Fatalf("upsert: %+v", msgs[0].Parts)
	}
	if err := s.UpsertPart(ctx, Part{ID: NewPartID(), MessageID: "msg_missing", Type: PartText, Data: json.RawMessage(`{}`)}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("upsert missing msg err = %v", err)
	}

	// Fork before the third message copies the first two.
	f, err := s.ForkSession(ctx, a.ID, ids[2])
	if err != nil {
		t.Fatal(err)
	}
	if f.ID == a.ID || f.ForkedFrom != a.ID || !strings.HasSuffix(f.Title, "(fork #1)") {
		t.Fatalf("fork: %+v", f)
	}
	fm, _ := s.Messages(ctx, f.ID)
	if len(fm) != 2 || len(fm[0].Parts) != 2 || fm[0].Message.ID == ids[0] {
		t.Fatalf("fork messages: %+v", fm)
	}
	if src, _ := s.Messages(ctx, a.ID); len(src) != 4 {
		t.Fatal("source changed")
	}
	if _, err := s.ForkSession(ctx, a.ID, "msg_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("fork missing boundary err = %v", err)
	}
	if forkTitle("x (fork #1)") != "x (fork #2)" {
		t.Fatal("fork title increment")
	}

	// Revert.
	if _, err := s.RevertSession(ctx, a.ID, fm[0].Message.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revert to foreign message err = %v", err)
	}
	r, err := s.RevertSession(ctx, a.ID, ids[1])
	if err != nil || r.Revert == nil || r.Revert.MessageID != ids[1] {
		t.Fatalf("revert: %+v %v", r, err)
	}

	// Delete cascades to messages and parts.
	if err := s.DeleteSession(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Messages(ctx, a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("messages after delete err = %v", err)
	}
	if n := len(bus.Snapshot()); n == 0 || bus.Snapshot()[n-1].Type != event.TypeSessionDeleted {
		t.Fatal("expected session.deleted last")
	}
}

func TestRollbackPublishesNothing(t *testing.T) {
	ctx := context.Background()
	s, bus, _ := newTestStore(t)
	a, _ := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1"})
	m := Message{ID: NewMessageID(), SessionID: a.ID, Role: RoleUser}
	if err := s.AppendMessage(ctx, m); err != nil {
		t.Fatal(err)
	}
	n := len(bus.Snapshot())
	if err := s.AppendMessage(ctx, m); !errors.Is(err, ErrStorage) { // duplicate primary key
		t.Fatalf("dup err = %v", err)
	}
	if len(bus.Snapshot()) != n {
		t.Fatal("event published after rollback")
	}
	if msgs, _ := s.Messages(ctx, a.ID); len(msgs) != 1 {
		t.Fatalf("messages = %d", len(msgs))
	}
}

func TestDeleteRemovesChildSessions(t *testing.T) {
	ctx := context.Background()
	s, bus, _ := newTestStore(t)
	a, _ := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1"})
	c, _ := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1", ParentID: a.ID})
	if err := s.DeleteSession(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetSession(ctx, c.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("child err = %v", err)
	}
	evs := bus.Snapshot()
	if len(evs) < 4 || !strings.Contains(string(evs[len(evs)-2].Data), c.ID) {
		t.Fatalf("child deleted event should precede parent")
	}
}

func TestSetAutoTitleCompareAndSet(t *testing.T) {
	ctx := context.Background()
	s, bus, _ := newTestStore(t)
	a, err := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1"})
	if err != nil || !a.TitleAuto {
		t.Fatalf("default title not automatic: %+v %v", a, err)
	}
	named := "Named"
	if b, _ := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1", Title: &named}); b.TitleAuto {
		t.Fatal("given title is automatic")
	}
	// A stale expected title does not apply.
	if _, ok, err := s.SetAutoTitle(ctx, a.ID, "other", "X"); ok || err != nil {
		t.Fatalf("stale: %v %v", ok, err)
	}
	n := len(bus.Snapshot())
	got, ok, err := s.SetAutoTitle(ctx, a.ID, a.Title, "Generated")
	if !ok || err != nil || got.Title != "Generated" || got.TitleAuto {
		t.Fatalf("set: %+v %v %v", got, ok, err)
	}
	if ev := bus.Snapshot()[n:]; len(ev) != 1 || ev[0].Type != event.TypeSessionUpdated {
		t.Fatalf("events = %v", types(bus))
	}
	// At most once: the title is no longer automatic.
	if _, ok, _ := s.SetAutoTitle(ctx, a.ID, "Generated", "Again"); ok {
		t.Fatal("second generated title applied")
	}
	// A rename makes a fresh session non-automatic.
	c, _ := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1"})
	if r, _ := s.RenameSession(ctx, c.ID, "Mine"); r.TitleAuto {
		t.Fatal("rename kept the title automatic")
	}
	if _, ok, _ := s.SetAutoTitle(ctx, c.ID, "Mine", "Generated"); ok {
		t.Fatal("generated title beat a rename")
	}
}

func TestSetSessionDirectory(t *testing.T) {
	ctx := context.Background()
	st, bus, _ := newTestStore(t)
	s, err := st.CreateSession(ctx, CreateSession{ProjectID: "prj_1"})
	if err != nil {
		t.Fatal(err)
	}
	if s.Directory != "" {
		t.Fatalf("new session directory = %q", s.Directory)
	}
	got, err := st.SetSessionDirectory(ctx, s.ID, "/tmp/wt/feature")
	if err != nil || got.Directory != "/tmp/wt/feature" {
		t.Fatalf("set: %+v %v", got, err)
	}
	if again, _ := st.GetSession(ctx, s.ID); again.Directory != "/tmp/wt/feature" {
		t.Fatalf("read back = %q", again.Directory)
	}
	if got, err = st.SetSessionDirectory(ctx, s.ID, ""); err != nil || got.Directory != "" {
		t.Fatalf("clear: %+v %v", got, err)
	}
	n := 0
	for _, e := range bus.Snapshot() {
		if e.Type == event.TypeSessionUpdated {
			n++
		}
	}
	if n < 2 {
		t.Fatalf("session.updated = %d", n)
	}
	if _, err := st.SetSessionDirectory(ctx, "ses_missing", "/x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}
