package vulnsource

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/session"
)

func newTestCache(t *testing.T) *Cache {
	t.Helper()
	db, err := session.Open(context.Background(), filepath.Join(t.TempDir(), "bellu.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return NewCache(db)
}

func TestCacheUpsertReplacesSameKeyAndKeepsOtherSources(t *testing.T) {
	ctx := context.Background()
	c := newTestCache(t)
	if _, ok, err := c.Get(ctx, "npm", "a", "1", "basic"); ok || err != nil {
		t.Fatalf("empty get = %v %v", ok, err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(c.Upsert(ctx, CacheEntry{Ecosystem: "npm", Name: "a", Version: "1", Source: "basic", FetchedAt: 10, Advisories: []byte(`[{"id":"X"}]`)}))
	must(c.Upsert(ctx, CacheEntry{Ecosystem: "npm", Name: "a", Version: "1", Source: "hosted", FetchedAt: 5}))
	must(c.Upsert(ctx, CacheEntry{Ecosystem: "npm", Name: "a", Version: "1", Source: "basic", FetchedAt: 20}))
	got, ok, err := c.Get(ctx, "npm", "a", "1", "basic")
	if err != nil || !ok || got.FetchedAt != 20 || string(got.Advisories) != "[]" {
		t.Fatalf("basic = %+v %v %v", got, ok, err)
	}
	other, ok, _ := c.Get(ctx, "npm", "a", "1", "hosted")
	if !ok || other.FetchedAt != 5 {
		t.Fatalf("hosted entry lost: %+v %v", other, ok)
	}
}

func TestReplaceGapsIsPerAsset(t *testing.T) {
	ctx := context.Background()
	c := newTestCache(t)
	g := func(purl, cause string) GapRow {
		return GapRow{Purl: purl, Ecosystem: "npm", Name: purl, Version: "1", Cause: cause, Source: "basic", ObservedAt: 1}
	}
	if err := c.ReplaceGaps(ctx, "a1", []GapRow{g("p1", "timeout"), g("p2", "osv_error")}); err != nil {
		t.Fatal(err)
	}
	if err := c.ReplaceGaps(ctx, "a2", []GapRow{g("p1", "timeout")}); err != nil {
		t.Fatal(err)
	}
	if err := c.ReplaceGaps(ctx, "a1", []GapRow{g("p3", "online_lookups_off")}); err != nil {
		t.Fatal(err)
	}
	a1, _ := c.Gaps(ctx, "a1")
	a2, _ := c.Gaps(ctx, "a2")
	if len(a1) != 1 || a1[0].Purl != "p3" || a1[0].AssetID != "a1" || len(a2) != 1 {
		t.Fatalf("a1=%+v a2=%+v", a1, a2)
	}
	if err := c.ReplaceGaps(ctx, "a1", nil); err != nil {
		t.Fatal(err)
	}
	if a1, _ = c.Gaps(ctx, "a1"); len(a1) != 0 {
		t.Fatalf("a1 not cleared: %+v", a1)
	}
}
