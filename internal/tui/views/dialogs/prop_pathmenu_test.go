package dialogs

import (
	"context"
	"errors"
	"io/fs"
	"slices"
	"testing"
	"testing/fstest"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/term"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// Feature: bellu-code-tui, Property 92: The Path_Menu lists only the actions that can run
// **Validates: Requirements 22.59, 22.61, 22.62**
func TestPropPathMenuListsOnlyActionsThatCanRun(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		sshConn := rapid.Bool().Draw(t, "SSH_CONNECTION")
		sshTTY := rapid.Bool().Draw(t, "SSH_TTY")
		goos := rapid.SampledFrom([]string{"linux", "darwin", "windows", "freebsd"}).Draw(t, "goos")
		kind := rapid.SampledFrom([]string{"dir", "file", "missing"}).Draw(t, "kind")
		haveOpener := rapid.SampledFrom([]string{"none", "right", "other"}).Draw(t, "opener")
		path := "/" + rapid.StringMatching(`[a-z]{1,8}(/[a-z]{1,8}){0,3}`).Draw(t, "path")

		env := PathEnv{
			Getenv: func(k string) string {
				if (k == "SSH_CONNECTION" && sshConn) || (k == "SSH_TTY" && sshTTY) {
					return "set"
				}
				return ""
			},
			GOOS: goos,
			LookPath: func(n string) (string, error) {
				if haveOpener == "right" && n == term.OpenerName(goos) {
					return "/bin/" + n, nil
				}
				if haveOpener == "other" && n != term.OpenerName(goos) {
					return "/bin/" + n, nil
				}
				return "", errors.New("not found")
			},
			Stat: func(string) (fs.FileInfo, error) {
				switch kind {
				case "dir":
					return fstest.MapFS{"d": {Mode: fs.ModeDir}}.Stat("d")
				case "file":
					return fstest.MapFS{"f": {Data: []byte("x")}}.Stat("f")
				}
				return nil, fs.ErrNotExist
			},
		}
		items := PathMenuItems(path, env)
		if len(items) == 0 || items[0].ID != PathCopy || items[0].Title != "Copy path" {
			t.Fatalf("Copy path must be listed first: %+v", items)
		}
		want := !sshConn && !sshTTY && kind == "dir" && haveOpener == "right"
		var reveal []Item
		for _, it := range items[1:] {
			reveal = append(reveal, it)
		}
		if got := len(reveal) == 1 && reveal[0].ID == PathReveal && reveal[0].Title == "Reveal folder"; got != want || len(reveal) > 1 {
			t.Fatalf("Reveal folder listed = %v, want %v (ssh %v/%v %s %s opener %s): %+v", got, want, sshConn, sshTTY, goos, kind, haveOpener, items)
		}

		// Choosing an item emits the effect with the path; opening runs the
		// platform opener with the path as its only argument.
		for i, it := range items {
			m := NewPathMenu(path, env)
			for range i {
				m.Key(k("down"))
			}
			if r := m.Key(k("enter")); !r.Done || !r.Accepted || r.Value != it.ID {
				t.Fatalf("item %d: %+v", i, r)
			}
			em := m.Drain()
			wantKind := EffCopyPath
			if it.ID == PathReveal {
				wantKind = EffOpenPath
			}
			if len(em.Effects) != 1 || em.Effects[0].Kind != wantKind || em.Effects[0].Args["path"] != path {
				t.Fatalf("item %d effects %+v", i, em.Effects)
			}
		}
		if want {
			var name string
			var args []string
			err := term.OpenPath(term.OpenEnv{GOOS: goos, LookPath: env.LookPath, Run: func(_ context.Context, n string, a []string) error {
				name, args = n, slices.Clone(a)
				return nil
			}}, path)
			if err != nil || name != term.OpenerName(goos) || !slices.Equal(args, []string{path}) {
				t.Fatalf("opener %q %q err %v, want %q [%s]", name, args, err, term.OpenerName(goos), path)
			}
		}
	})
}
