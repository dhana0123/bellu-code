package dialogs

import (
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

func pathEnv(ssh, dir, opener bool) PathEnv {
	return PathEnv{
		Getenv: func(k string) string {
			if ssh && k == "SSH_TTY" {
				return "/dev/pts/1"
			}
			return ""
		},
		GOOS: "linux",
		LookPath: func(n string) (string, error) {
			if !opener {
				return "", errors.New("missing")
			}
			return "/usr/bin/" + n, nil
		},
		Stat: func(p string) (fs.FileInfo, error) {
			if dir {
				return fstest.MapFS{"d": {Mode: fs.ModeDir}}.Stat("d")
			}
			return nil, fs.ErrNotExist
		},
	}
}

// Feature: bellu-code-tui, Property 92: The Path_Menu lists only the actions that can run
// **Validates: Requirements 22.59, 22.61, 22.62**
func TestPathMenuPropRevealOnlyWhenItCanRun(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		ssh, dir, opener := rapid.Bool().Draw(t, "ssh"), rapid.Bool().Draw(t, "dir"), rapid.Bool().Draw(t, "opener")
		path := "/" + rapid.StringMatching(`[a-z]{1,8}`).Draw(t, "path")
		items := PathMenuItems(path, pathEnv(ssh, dir, opener))
		if len(items) == 0 || items[0].ID != PathCopy || items[0].Title != "Copy path" {
			t.Fatalf("copy first: %+v", items)
		}
		reveal := len(items) == 2 && items[1].ID == PathReveal && items[1].Title == "Reveal folder"
		if reveal != (!ssh && dir && opener) || len(items) > 2 {
			t.Fatalf("ssh=%v dir=%v opener=%v items=%+v", ssh, dir, opener, items)
		}
	})
}

func TestPathMenuEmitsTheEffectOfTheChosenItem(t *testing.T) {
	m := NewPathMenu("/p/x", pathEnv(false, true, true))
	r := m.Key(k("enter"))
	if !r.Done || !r.Accepted {
		t.Fatalf("%+v", r)
	}
	em := m.Drain()
	if len(em.Effects) != 1 || em.Effects[0].Kind != EffCopyPath || em.Effects[0].Args["path"] != "/p/x" {
		t.Fatalf("%+v", em)
	}
	m = NewPathMenu("/p/x", pathEnv(false, true, true))
	m.Key(k("down"))
	m.Key(k("enter"))
	if em := m.Drain(); len(em.Effects) != 1 || em.Effects[0].Kind != EffOpenPath {
		t.Fatalf("%+v", em)
	}
	m = NewPathMenu("/p/x", pathEnv(false, true, true))
	if r := m.Key(k("esc")); !r.Done || r.Accepted || len(m.Drain().Effects) != 0 {
		t.Fatalf("cancel: %+v", r)
	}
}

func TestPathMenuIsRegistered(t *testing.T) {
	f, ok := Lookup(KindPathMenu)
	if !ok {
		t.Fatal("not registered")
	}
	if f(Env{}, PathMenuState("")) != nil {
		t.Fatal("empty path gives no dialog")
	}
	if e := f(Env{}, PathMenuState("/x")); e == nil || e.Dialog.(*PathMenu).Path() != "/x" {
		t.Fatal("dialog")
	}
	_ = store.DialogState{}
}
