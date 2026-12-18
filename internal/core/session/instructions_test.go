package session

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

func userMsg(t *testing.T, s *Store, sid string) string {
	t.Helper()
	id := NewMessageID()
	if err := s.AppendMessage(context.Background(), Message{ID: id, SessionID: sid, Role: RoleUser}); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestInstructionBaselineKeptAndSurvivesReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "bellu.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	db.Exec(`INSERT INTO project (id, root, name, time_created) VALUES ('prj_1','/a','a',1)`)
	s := NewStore(db, nil)
	sess, err := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.GetInstructionState(ctx, sess.ID); ok || err != nil {
		t.Fatalf("state before start: ok=%v err=%v", ok, err)
	}
	if _, err := s.InstructionBaseline(ctx, sess.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("baseline before start err = %v", err)
	}
	first := []InstructionValue{{"file:/a/AGENTS.md", "rules"}, {"environment", "env"}, {"date", "Tuesday"}}
	if err := s.StartInstructions(ctx, sess.ID, first); err != nil {
		t.Fatal(err)
	}
	// A second start keeps the first baseline.
	if err := s.StartInstructions(ctx, sess.ID, []InstructionValue{{"date", "Wednesday"}}); err != nil {
		t.Fatal(err)
	}
	db.Close()

	db, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s = NewStore(db, nil)
	got, err := s.InstructionBaseline(ctx, sess.ID)
	if err != nil || !reflect.DeepEqual(got, first) {
		t.Fatalf("baseline = %v %v, want %v", got, err, first)
	}
	st, _, _ := s.GetInstructionState(ctx, sess.ID)
	if !reflect.DeepEqual(st.Initial, HashInstructions(first)) || !reflect.DeepEqual(st.Current, st.Initial) {
		t.Fatalf("state = %+v", st)
	}
}

func TestInstructionUpdateAndCommittedRevert(t *testing.T) {
	ctx := context.Background()
	s, bus, _ := newTestStore(t)
	sess, _ := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1"})
	base := []InstructionValue{{"date", "Tuesday"}}
	upd := InstructionUpdate{SessionID: sess.ID, Text: "x", Current: base}
	upd.MessageID = NewMessageID()
	if err := s.AddInstructionUpdate(ctx, upd); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update without state err = %v", err)
	}
	if err := s.StartInstructions(ctx, sess.ID, base); err != nil {
		t.Fatal(err)
	}
	userMsg(t, s, sess.ID)

	add := func(text, date string) string {
		t.Helper()
		id := NewMessageID()
		if err := s.AddInstructionUpdate(ctx, InstructionUpdate{MessageID: id, SessionID: sess.ID, TurnID: "trn_1",
			Agent: "build", Text: text, Current: []InstructionValue{{"date", date}}}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	mark := len(bus.Snapshot())
	first := add("now wednesday", "Wednesday")
	evs := bus.Snapshot()[mark:]
	if len(evs) != 2 || evs[0].Type != "message.updated" || evs[1].Type != "message.part.updated" {
		t.Fatalf("events = %v", types(bus)[mark:])
	}
	boundary := userMsg(t, s, sess.ID)
	add("now thursday", "Thursday")

	current := func() []InstructionHash {
		st, _, err := s.GetInstructionState(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		return st.Current
	}
	if got := current(); !reflect.DeepEqual(got, HashInstructions([]InstructionValue{{"date", "Thursday"}})) {
		t.Fatalf("current = %v", got)
	}
	msgs, _ := s.Messages(ctx, sess.ID)
	m := msgs[1]
	if m.Message.ID != first || !m.Message.Synthetic || m.Message.Role != RoleUser || len(m.Parts) != 1 ||
		string(m.Parts[0].Data) != `{"text":"now wednesday"}` {
		t.Fatalf("update message = %+v", m)
	}

	// A staged revert alone keeps the current state.
	if _, err := s.SetRevert(ctx, sess.ID, Revert{MessageID: boundary}); err != nil {
		t.Fatal(err)
	}
	if got := current(); got[0].Hash != HashInstruction("Thursday") {
		t.Fatalf("staged revert changed current: %v", got)
	}
	// Committing it deletes the Thursday update: back to Wednesday.
	if _, err := s.CommitRevert(ctx, sess.ID); err != nil {
		t.Fatal(err)
	}
	if got := current(); got[0].Hash != HashInstruction("Wednesday") {
		t.Fatalf("after revert current = %v", got)
	}
	// Reverting past every update falls back to the baseline.
	if _, err := s.SetRevert(ctx, sess.ID, Revert{MessageID: first}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CommitRevert(ctx, sess.ID); err != nil {
		t.Fatal(err)
	}
	if got := current(); !reflect.DeepEqual(got, HashInstructions(base)) {
		t.Fatalf("after full revert current = %v", got)
	}
	st, _, _ := s.GetInstructionState(ctx, sess.ID)
	if !reflect.DeepEqual(st.Initial, HashInstructions(base)) {
		t.Fatalf("baseline changed: %v", st.Initial)
	}
}
