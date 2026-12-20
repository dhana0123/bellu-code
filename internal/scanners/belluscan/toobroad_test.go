package belluscan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	sqlitemigrations "github.com/dhana0123/bellu-code/migrations/sqlite"
)

// withHome points homeDir at dir for one test.
func withHome(t *testing.T, dir string) {
	t.Helper()
	prev := homeDir
	homeDir = func() string { return filepath.Clean(dir) }
	t.Cleanup(func() { homeDir = prev })
}

func TestTooBroad(t *testing.T) {
	withHome(t, "/home/u")
	for p, want := range map[string]bool{
		"/home/u":          true,
		"/home/u/":         true,
		"/home":            true,
		"/home/u/project":  false,
		"/home/u2":         false,
		"/srv/code":        false,
		"/home/u/a/b/../c": false,
	} {
		if got := TooBroad(p); got != want {
			t.Errorf("TooBroad(%q) = %v, want %v", p, got, want)
		}
	}
	withHome(t, "")
	if TooBroad("/home/u") {
		t.Error("an unknown home directory refuses nothing")
	}
}

func TestValidateDirectoryRefusesHome(t *testing.T) {
	home := t.TempDir()
	project := filepath.Join(home, "project")
	if err := os.Mkdir(project, 0o755); err != nil {
		t.Fatal(err)
	}
	withHome(t, home)
	var bad *InvalidDirectoryError
	if _, err := ValidateDirectory(home); !errors.As(err, &bad) {
		t.Fatalf("home: %v, want InvalidDirectoryError", err)
	}
	if _, err := ValidateDirectory(filepath.Dir(home)); !errors.As(err, &bad) {
		t.Fatalf("parent of home: %v, want InvalidDirectoryError", err)
	}
	if _, err := ValidateDirectory(project); err != nil {
		t.Fatalf("project inside home: %v", err)
	}
}

// A root that came from the environment once (the server started in ~) and is
// no longer configured becomes removable, and a too-broad one stops auto-scanning.
func TestStaleEnvRootBecomesRemovable(t *testing.T) {
	ctx := context.Background()
	withHome(t, "/home/u")
	db := openDB(t, t.TempDir(), sqlitemigrations.FS)
	store, err := OpenScanRootStore(ctx, db, []string{"/home/u", "/w/kept"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetAutoScan(ctx, "/home/u", true); err != nil {
		t.Fatal(err)
	}
	store, err = OpenScanRootStore(ctx, db, []string{"/w/kept"})
	if err != nil {
		t.Fatal(err)
	}
	byPath := map[string]Root{}
	for _, r := range store.List() {
		byPath[r.Path] = r
	}
	if r := byPath["/home/u"]; r.Source != SourceUser || r.AutoScan {
		t.Fatalf("stale home root %+v, want source user and auto-scan off", r)
	}
	if byPath["/w/kept"].Source != SourceEnv {
		t.Fatalf("configured root lost its env source: %+v", byPath["/w/kept"])
	}
	if ok, err := store.Remove(ctx, "/home/u"); err != nil || !ok {
		t.Fatalf("remove stale root: %v %v", ok, err)
	}
	if _, err := store.Remove(ctx, "/w/kept"); !errors.Is(err, ErrEnvRoot) {
		t.Fatalf("configured env root must stay: %v", err)
	}
}
