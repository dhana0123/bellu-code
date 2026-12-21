package intellogin

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeVault struct {
	m       map[string]string
	failPut map[string]bool
}

func newFakeVault() *fakeVault { return &fakeVault{m: map[string]string{}, failPut: map[string]bool{}} }

func (v *fakeVault) Get(_ context.Context, e string) (string, bool, error) {
	s, ok := v.m[e]
	return s, ok, nil
}
func (v *fakeVault) Put(_ context.Context, e, s string) error {
	if v.failPut[e] {
		return errors.New("put failed")
	}
	v.m[e] = s
	return nil
}
func (v *fakeVault) Delete(_ context.Context, e string) error { delete(v.m, e); return nil }

var testConn = Connection{Email: "a@b.c", Name: "A", IntelURL: "https://intel.example", VerifiedAt: time.Unix(1700000000, 0).UTC()}

func TestStoreSaveLoadClear(t *testing.T) {
	ctx := context.Background()
	v := newFakeVault()
	s := NewStore(v)
	if _, ok, _ := s.Connection(ctx); ok {
		t.Fatal("connection before save")
	}
	if err := s.Save(ctx, "rt1", "at1", testConn); err != nil {
		t.Fatal(err)
	}
	if rt, ok, _ := s.RefreshToken(ctx); !ok || rt != "rt1" {
		t.Fatalf("rt %q %v", rt, ok)
	}
	c, ok, _ := s.Connection(ctx)
	if !ok || c.Email != testConn.Email || !c.VerifiedAt.Equal(testConn.VerifiedAt) || c.IntelURL != testConn.IntelURL {
		t.Fatalf("%+v %v", c, ok)
	}
	if err := s.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	if len(v.m) != 0 {
		t.Fatalf("entries left: %v", v.m)
	}
}

func TestStoreSaveRollsBackOnAccountFailure(t *testing.T) {
	ctx := context.Background()
	v := newFakeVault()
	s := NewStore(v)
	if err := s.Save(ctx, "old", "oldat", testConn); err != nil {
		t.Fatal(err)
	}
	v.failPut[EntryAccount] = true
	if err := s.Save(ctx, "new", "newat", testConn); err == nil {
		t.Fatal("expected error")
	}
	if v.m[EntryRefreshToken] != "old" {
		t.Fatalf("refresh token not restored: %q", v.m[EntryRefreshToken])
	}

	v2 := newFakeVault()
	v2.failPut[EntryAccount] = true
	if err := NewStore(v2).Save(ctx, "x", "y", testConn); err == nil {
		t.Fatal("expected error")
	}
	if len(v2.m) != 0 {
		t.Fatalf("entry left after failed first save: %v", v2.m)
	}
}

func TestStoreCorruptAccountIsNotFound(t *testing.T) {
	v := newFakeVault()
	v.m[EntryAccount] = "{not json"
	if _, ok, err := NewStore(v).Connection(context.Background()); ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
}

func TestStoreThreeEntries(t *testing.T) {
	ctx := context.Background()
	v := newFakeVault()
	s := NewStore(v)
	if at, ok, _ := s.AccessToken(ctx); ok || at != "" {
		t.Fatalf("access token before save: %q %v", at, ok)
	}
	if err := s.Save(ctx, "rt1", "at1", testConn); err != nil {
		t.Fatal(err)
	}
	if len(v.m) != 3 || v.m[EntryRefreshToken] != "rt1" || v.m[EntryAccessToken] != "at1" || v.m[EntryAccount] == "" {
		t.Fatalf("entries: %v", v.m)
	}
	if at, ok, _ := s.AccessToken(ctx); !ok || at != "at1" {
		t.Fatalf("at %q %v", at, ok)
	}
	if err := s.SaveTokens(ctx, "rt2", "at2"); err != nil {
		t.Fatal(err)
	}
	if v.m[EntryRefreshToken] != "rt2" || v.m[EntryAccessToken] != "at2" {
		t.Fatalf("rotated: %v", v.m)
	}
	if err := s.Save(ctx, "", "at", testConn); err == nil {
		t.Fatal("empty refresh token accepted")
	}
	if err := s.Save(ctx, "rt", "", testConn); err == nil {
		t.Fatal("empty access token accepted")
	}
	if err := s.Clear(ctx); err != nil || len(v.m) != 0 {
		t.Fatalf("%v %v", err, v.m)
	}
}

func TestStoreSaveRollsBackOnAccessTokenFailure(t *testing.T) {
	ctx := context.Background()
	v := newFakeVault()
	s := NewStore(v)
	_ = s.Save(ctx, "old", "oldat", testConn)
	v.failPut[EntryAccessToken] = true
	if err := s.Save(ctx, "new", "newat", testConn); err == nil {
		t.Fatal("expected error")
	}
	if v.m[EntryRefreshToken] != "old" || v.m[EntryAccessToken] != "oldat" {
		t.Fatalf("not restored: %v", v.m)
	}
	if err := s.SaveTokens(ctx, "new", "newat"); err == nil {
		t.Fatal("expected error")
	}
	if v.m[EntryRefreshToken] != "old" {
		t.Fatalf("SaveTokens did not roll back: %v", v.m)
	}
}
