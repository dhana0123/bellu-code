package main

import (
	"context"
	"sort"
	"testing"

	"pgregory.net/rapid"

	"github.com/bellu/bellucode/services/bellud/internal/graph/identity"
	"github.com/bellu/bellucode/services/bellud/internal/scanners"
	"github.com/bellu/bellucode/services/bellud/internal/scanners/belluscan"
	"github.com/bellu/bellucode/services/bellud/internal/store/sqlite"
	sqlitemigrations "github.com/bellu/bellucode/services/bellud/migrations/sqlite"
)

// Feature: bellu-scan, Property 54: Scan_Root persistence (resolveTarget part)
// **Validates: Requirements 33.10, 33.11**
// After any Add/Remove/restart sequence, resolveTarget resolves a repository id
// exactly when its root is in the store's current set.
func TestPropertyResolveTargetObservesCurrentRoots(t *testing.T) {
	ctx := context.Background()
	pool := []string{"/w/a", "/w/b", "/w/c", "/w/d", "/w/e"}
	rapid.Check(t, func(rt *rapid.T) {
		env := rapid.SliceOfNDistinct(rapid.SampledFrom(pool), 0, 2, func(s string) string { return s }).Draw(rt, "env")
		db, err := sqlite.Open(ctx, t.TempDir(), "ws1", sqlite.Options{Migrations: sqlitemigrations.FS})
		if err != nil {
			rt.Fatal(err)
		}
		defer db.Close()
		store, err := belluscan.OpenScanRootStore(ctx, db, env)
		if err != nil {
			rt.Fatal(err)
		}
		cur := func() []string { return store.Roots() } // read through the variable: a restart swaps the store
		res := resolveTargetFrom(cur)
		for _, op := range rapid.SliceOfN(rapid.SampledFrom([]string{"add", "remove", "restart"}), 0, 15).Draw(rt, "ops") {
			p := rapid.SampledFrom(pool).Draw(rt, "path")
			switch op {
			case "add":
				_, _, _ = store.Add(ctx, p, belluscan.SourceAPI)
			case "remove":
				_, _ = store.Remove(ctx, p)
			case "restart":
				if store, err = belluscan.OpenScanRootStore(ctx, db, env); err != nil {
					rt.Fatal(err)
				}
			}
			in := map[string]bool{}
			for _, r := range store.Roots() {
				in[r] = true
			}
			for _, q := range pool {
				id, _ := identity.Hash("repository", map[string]string{"path": q})
				got, ok, err := res(ctx, scanners.TargetRepository, string(id))
				if err != nil || ok != in[q] || (ok && got.Path != q) {
					roots := store.Roots()
					sort.Strings(roots)
					rt.Fatalf("after %s %s: resolve(%s)=%v,%v (roots %v)", op, p, q, ok, err, roots)
				}
			}
		}
	})
}
