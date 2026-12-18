package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"pgregory.net/rapid"
)

// Feature: bellu-codemode-worktree-background, Property 4: A worktree removal never succeeds on uncommitted changes without force
//
// **Validates: Requirements 4.4, 4.5**
func TestProperty4RemoveRefusesUncommittedChanges(t *testing.T) {
	m := repo(t)
	ctx := context.Background()
	n := 0
	rapid.Check(t, func(rt *rapid.T) {
		n++
		w, err := m.Create(ctx, fmt.Sprintf("prop/%d", n))
		if err != nil {
			rt.Fatal(err)
		}
		dirty := false
		for _, change := range rapid.SliceOfN(rapid.IntRange(0, 3), 0, 3).Draw(rt, "changes") {
			switch change {
			case 0: // edit a tracked file
				_ = os.WriteFile(filepath.Join(w.Directory, "a.txt"), []byte("edited\n"), 0o644)
				dirty = true
			case 1: // add an untracked file
				_ = os.WriteFile(filepath.Join(w.Directory, fmt.Sprintf("new%d.txt", n)), []byte("x"), 0o644)
				dirty = true
			case 2: // add and stage a file
				_ = os.WriteFile(filepath.Join(w.Directory, "staged.txt"), []byte("s"), 0o644)
				gitIn(t, w.Directory, "add", "staged.txt")
				dirty = true
			case 3: // delete a tracked file
				_ = os.Remove(filepath.Join(w.Directory, "a.txt"))
				dirty = true
			}
		}
		if rapid.Bool().Draw(rt, "commit") && dirty {
			gitIn(t, w.Directory, "add", "-A")
			gitIn(t, w.Directory, "commit", "-q", "-m", "work")
			dirty = false
		}
		err = m.Remove(ctx, w.Directory, false)
		if dirty {
			if !errors.Is(err, ErrDirty) {
				rt.Fatalf("dirty remove err = %v", err)
			}
			if _, serr := os.Stat(w.Directory); serr != nil {
				rt.Fatal("dirty worktree folder was deleted")
			}
			if err := m.Remove(ctx, w.Directory, true); err != nil {
				rt.Fatalf("forced remove: %v", err)
			}
		} else if err != nil {
			rt.Fatalf("clean remove err = %v", err)
		}
		if _, serr := os.Stat(w.Directory); !os.IsNotExist(serr) {
			rt.Fatal("folder kept after remove")
		}
	})
}
