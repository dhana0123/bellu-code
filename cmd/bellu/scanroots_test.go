package main

import (
	"os"
	"testing"
)

// Starting the server in the home directory must not make all of it a scan root.
func TestScanRootsSkipsHomeDirectory(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("no home directory")
	}
	t.Setenv("BELLU_SCAN_ROOTS", "")
	if got := scanRoots(home); len(got) != 0 {
		t.Fatalf("scanRoots(home) = %v, want none", got)
	}
	t.Setenv("BELLU_SCAN_ROOTS", home+":/srv/code")
	if got := scanRoots("/repo"); len(got) != 1 || got[0] != "/srv/code" {
		t.Fatalf("scanRoots with home in BELLU_SCAN_ROOTS = %v, want [/srv/code]", got)
	}
	t.Setenv("BELLU_SCAN_ROOTS", "")
	if got := scanRoots("/srv/repo"); len(got) != 1 || got[0] != "/srv/repo" {
		t.Fatalf("scanRoots(/srv/repo) = %v", got)
	}
}
