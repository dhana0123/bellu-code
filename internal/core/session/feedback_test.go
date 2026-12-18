package session

import (
	"context"
	"errors"
	"testing"
)

func TestMessageFeedbackStore(t *testing.T) {
	ctx := context.Background()
	s, _, db := newTestStore(t)
	ses, err := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1"})
	if err != nil {
		t.Fatal(err)
	}
	other, _ := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1"})
	m := Message{ID: NewMessageID(), SessionID: ses.ID, Role: "assistant"}
	if err := s.AppendMessage(ctx, m); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetMessageFeedback(ctx, ses.ID, m.ID, "meh"); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad value err = %v", err)
	}
	if _, err := s.SetMessageFeedback(ctx, other.ID, m.ID, "good"); !errors.Is(err, ErrNotFound) {
		t.Errorf("wrong session err = %v", err)
	}
	if _, err := s.SetMessageFeedback(ctx, ses.ID, m.ID, "good"); err != nil {
		t.Fatal(err)
	}
	f, err := s.SetMessageFeedback(ctx, ses.ID, m.ID, "bad")
	if err != nil || f.Value != "bad" {
		t.Fatalf("set = %+v %v", f, err)
	}
	list, err := s.ListMessageFeedback(ctx, ses.ID)
	if err != nil || len(list) != 1 || list[0].Value != "bad" {
		t.Fatalf("list = %+v %v", list, err)
	}
	if err := s.DeleteMessageFeedback(ctx, ses.ID, m.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteMessageFeedback(ctx, ses.ID, m.ID); err != nil {
		t.Fatalf("second delete: %v", err)
	}
	if list, _ := s.ListMessageFeedback(ctx, ses.ID); len(list) != 0 || list == nil {
		t.Fatalf("after delete = %#v", list)
	}
	// Deleting the session removes its feedback.
	if _, err := s.SetMessageFeedback(ctx, ses.ID, m.ID, "good"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSession(ctx, ses.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM message_feedback`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rows after session delete = %d %v", n, err)
	}
}
