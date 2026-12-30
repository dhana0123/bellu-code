package statefiles

import (
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
)

func TestStashOrderCapAndPersist(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, nil)
	for i := 0; i < StashLimit+3; i++ {
		s.StashPush(StashEntry{Text: "d" + strconv.Itoa(i)})
	}
	l := s.StashList()
	if len(l) != StashLimit || l[0].Text != "d52" || l[StashLimit-1].Text != "d3" {
		t.Fatalf("cap/order wrong: %d %q %q", len(l), l[0].Text, l[len(l)-1].Text)
	}
	r := Open(dir, nil)
	if !reflect.DeepEqual(r.StashList(), l) {
		t.Fatalf("not equal: %d vs %d; %+v vs %+v", len(r.StashList()), len(l), r.StashList()[:1], l[:1])
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "tui", "*.tmp")); len(m) != 0 {
		t.Fatalf("temp files left: %v", m)
	}
}

func TestStashPopDeleteAttachments(t *testing.T) {
	s := NewMemory()
	if s.StashPush(StashEntry{}) {
		t.Fatal("empty entry saved")
	}
	s.StashPush(StashEntry{Text: "a\nsecond"})
	s.StashPush(StashEntry{Text: "b", Attachments: []StashAttachment{{Label: "x.png", Ref: "r1", Mime: "image/png"}}})
	s.StashPush(StashEntry{Text: "c"})
	if !s.StashDelete(1) {
		t.Fatal("delete")
	}
	if l := s.StashList(); len(l) != 2 || l[0].Text != "c" || l[1].Text != "a\nsecond" || l[1].FirstLine() != "a" {
		t.Fatalf("after delete %+v", l)
	}
	e, ok := s.StashPop()
	if !ok || e.Text != "c" || len(s.StashList()) != 1 {
		t.Fatal("pop")
	}
	s.StashPush(StashEntry{Text: "z", Attachments: []StashAttachment{{Label: "f", Ref: "r"}}})
	e, _ = s.StashPop()
	if e.Text != "z" || len(e.Attachments) != 1 || e.Attachments[0].Ref != "r" {
		t.Fatalf("round trip %+v", e)
	}
	if _, ok := s.StashTake(9); ok || s.StashDelete(-1) {
		t.Fatal("out of range")
	}
}
