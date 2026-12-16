package session

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"pgregory.net/rapid"
)

// Feature: bellu-code-clean-rebuild, Property 15: Title constraint
//
// For any title, create and rename succeed exactly when the trimmed title is
// 1 to 256 characters long. Rejected requests leave the store unchanged.
//
// **Validates: Requirements 8.9**

func TestTitleConstraintProperty(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "bellu.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO project (id, root, name, time_created) VALUES ('prj_1','/prj_1','prj_1',1)`); err != nil {
		t.Fatal(err)
	}
	s := NewStore(db, nil)
	tick := int64(1_700_000_000_000)
	s.now = func() time.Time { tick++; return time.UnixMilli(tick) }

	seed, err := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1"})
	if err != nil {
		t.Fatal(err)
	}
	wantDefault := DefaultTitle(time.UnixMilli(tick))
	if seed.Title != wantDefault {
		t.Fatalf("default title = %q, want %q", seed.Title, wantDefault)
	}

	alphabet := []rune{'a', 'Z', '0', ' ', '\t', '\n', 'é', '世', '😀'}
	titleGen := rapid.Custom(func(rt *rapid.T) string {
		n := rapid.OneOf(rapid.IntRange(0, 4), rapid.IntRange(250, 260), rapid.IntRange(0, 300)).Draw(rt, "len")
		core := make([]rune, n)
		for i := range core {
			core[i] = rapid.SampledFrom(alphabet).Draw(rt, "rune")
		}
		pad := func(label string) string {
			return strings.Repeat(" ", rapid.IntRange(0, 5).Draw(rt, label))
		}
		return pad("lead") + string(core) + pad("trail")
	})

	rapid.Check(t, func(rt *rapid.T) {
		title := titleGen.Draw(rt, "title")
		trimmed := strings.TrimSpace(title)
		c := utf8.RuneCountInString(trimmed)
		ok := c >= 1 && c <= 256

		before, err := s.ListSessions(ctx, "prj_1")
		if err != nil {
			rt.Fatal(err)
		}

		// Create.
		created, err := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1", Title: &title})
		if ok {
			if err != nil {
				rt.Fatalf("create(%q) rejected: %v", title, err)
			}
			if created.Title != trimmed {
				rt.Fatalf("create stored %q, want %q", created.Title, trimmed)
			}
			got, err := s.GetSession(ctx, created.ID)
			if err != nil || got.Title != trimmed {
				rt.Fatalf("get after create: %q, %v", got.Title, err)
			}
		} else {
			if !errors.Is(err, ErrInvalidTitle) {
				rt.Fatalf("create(%q) err = %v, want ErrInvalidTitle", title, err)
			}
			after, err := s.ListSessions(ctx, "prj_1")
			if err != nil {
				rt.Fatal(err)
			}
			if !reflect.DeepEqual(before, after) {
				rt.Fatalf("rejected create changed the store")
			}
		}

		// Rename.
		target := seed.ID
		prev, err := s.GetSession(ctx, target)
		if err != nil {
			rt.Fatal(err)
		}
		renamed, err := s.RenameSession(ctx, target, title)
		if ok {
			if err != nil {
				rt.Fatalf("rename(%q) rejected: %v", title, err)
			}
			if renamed.Title != trimmed {
				rt.Fatalf("rename stored %q, want %q", renamed.Title, trimmed)
			}
		} else {
			if !errors.Is(err, ErrInvalidTitle) {
				rt.Fatalf("rename(%q) err = %v, want ErrInvalidTitle", title, err)
			}
			now, err := s.GetSession(ctx, target)
			if err != nil {
				rt.Fatal(err)
			}
			if !reflect.DeepEqual(prev, now) {
				rt.Fatalf("rejected rename changed the session: %+v -> %+v", prev, now)
			}
		}
	})
}
