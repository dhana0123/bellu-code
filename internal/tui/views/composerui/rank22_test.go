package composerui

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
)

func install(t *testing.T, now time.Time) *statefiles.Store {
	t.Helper()
	s := statefiles.NewMemory()
	composer.SetFrecency(&FileFrecency{File: s.Frecency(), Dir: "/proj", Now: func() time.Time { return now }})
	t.Cleanup(func() { composer.SetFrecency(nil) })
	return s
}

func names(items []composer.Item) []string {
	var o []string
	for _, i := range items {
		o = append(o, i.Kind+":"+i.Name)
	}
	return o
}

func TestRankItemsPutsRecentFileFirstAndAddsDirRows(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	s := install(t, now)
	for i := 0; i < 3; i++ { // score 3 beats the position gap: (1+3)/2 > 1
		s.Frecency().Record(filepath.Join("/proj", "src/b.go"), now.UnixMilli())
	}
	got := names(RankItems([]string{"src/a.go", "src/b.go", "doc/c.md"}, "s"))
	want := []string{"file:src/b.go", "file:src/a.go", "file:doc/c.md", "dir:src/"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestRankItemsWithoutStoreKeepsCoreOrder(t *testing.T) {
	composer.SetFrecency(nil)
	got := names(RankItems([]string{"b.go", "a.go"}, "z"))
	if len(got) != 2 || got[0] != "file:b.go" {
		t.Fatalf("got %v", got)
	}
}

func TestAcceptingAFileRecordsItAndADirectoryInsertsText(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	s := install(t, now)
	for _, tc := range []struct {
		item composer.Item
		text string
		rec  bool
	}{
		{composer.Item{Name: "src/a.go", Kind: "file"}, "", true},
		{composer.Item{Name: "src/", Kind: composer.DirKind}, "@src/", false},
	} {
		p := composer.NewPopup(composer.MentionPopup)
		in := composer.NewInput()
		in.Insert("@s")
		if !p.Update(in.Buffer.Text(), in.Cursor()) {
			t.Fatal("popup did not open")
		}
		p.SetItems([]composer.Item{tc.item})
		if !p.Accept(in) {
			t.Fatalf("accept %v failed", tc.item)
		}
		if tc.text != "" && in.Buffer.Text() != tc.text {
			t.Fatalf("text %q, want %q", in.Buffer.Text(), tc.text)
		}
		_, ok := s.Frecency().Get("/proj/" + tc.item.Name)
		if ok != tc.rec {
			t.Fatalf("%s recorded=%v, want %v", tc.item.Name, ok, tc.rec)
		}
	}
}
