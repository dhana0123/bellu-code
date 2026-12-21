package vulnsource

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/config"
)

const ogKey = "sk-own-graph-secret-123"

func ogServer(t *testing.T, h http.HandlerFunc) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var n atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		h(w, r)
	}))
	t.Cleanup(s.Close)
	return s, &n
}

func okList(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+ogKey {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	_, _ = w.Write([]byte(`{"graph":{"version":"1"},"items":[],"nextCursor":""}`))
}

func TestOwnGraphTestCodes(t *testing.T) {
	cases := []struct {
		name string
		h    http.HandlerFunc
		key  string
		want TestResult
	}{
		{"ok", okList, ogKey, TestResult{OK: true}},
		{"key rejected", okList, "wrong", TestResult{Code: CodeKeyRejected}},
		{"forbidden", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) }, ogKey, TestResult{Code: CodeKeyRejected}},
		{"server error", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }, ogKey, TestResult{Code: CodeUnreachable}},
		{"rate limited", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(429)
		}, ogKey, TestResult{Code: CodeUnreachable}},
		{"not json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("<html>")) }, ogKey, TestResult{Code: CodeIncompatibleResponse}},
		{"no items", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"graph":{"version":"1"}}`)) }, ogKey, TestResult{Code: CodeIncompatibleResponse}},
		{"404", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) }, ogKey, TestResult{Code: CodeIncompatibleResponse}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, _ := ogServer(t, c.h)
			if got := CheckOwnGraph(context.Background(), s.URL, config.Secret(c.key)); got != c.want {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestOwnGraphTestUnreachableAndTimeout(t *testing.T) {
	s, _ := ogServer(t, okList)
	url := s.URL
	s.Close()
	if got := CheckOwnGraph(context.Background(), url, ogKey); got.Code != CodeUnreachable {
		t.Fatalf("closed server: %+v", got)
	}
	slow, _ := ogServer(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if got := CheckOwnGraph(ctx, slow.URL, ogKey); got.Code != CodeTimeout {
		t.Fatalf("slow server: %+v", got)
	}
}

func TestOwnGraphTestURLInvalidSendsNothing(t *testing.T) {
	s, n := ogServer(t, okList)
	for _, u := range []string{"http://example.com", "ftp://x", "", "https://" + strings.Repeat("a", 2100), strings.Replace(s.URL, "http://", "http://u:p@", 1)} {
		if got := CheckOwnGraph(context.Background(), u, ogKey); got.Code != CodeURLInvalid {
			t.Fatalf("%.40q: %+v", u, got)
		}
	}
	if n.Load() != 0 {
		t.Fatal("request sent for invalid URL")
	}
}

type memKey struct {
	v        config.Secret
	ok       bool
	failPut  bool
	failDel  bool
	putCalls int
}

func (m *memKey) Get(context.Context) (config.Secret, bool, error) { return m.v, m.ok, nil }
func (m *memKey) Put(_ context.Context, k config.Secret) error {
	if m.failPut {
		return errors.New("vault down")
	}
	m.v, m.ok = k, true
	return nil
}
func (m *memKey) Delete(context.Context) error {
	if m.failDel {
		return errors.New("vault down")
	}
	m.v, m.ok = "", false
	return nil
}

type memURL struct {
	v       string
	ok      bool
	failSet bool
	failClr bool
}

func (m *memURL) Get(context.Context) (string, bool, error) { return m.v, m.ok, nil }
func (m *memURL) Set(_ context.Context, u string) error {
	if m.failSet {
		return errors.New("disk full")
	}
	m.v, m.ok = u, true
	return nil
}
func (m *memURL) Clear(context.Context) error {
	if m.failClr {
		return errors.New("disk full")
	}
	m.v, m.ok = "", false
	return nil
}

func TestOwnGraphSaveAndRemove(t *testing.T) {
	s, _ := ogServer(t, okList)
	k, u := &memKey{}, &memURL{}
	g := NewOwnGraph(k, u, nil)
	st, err := g.Save(context.Background(), s.URL, ogKey)
	if err != nil || !st.Configured || st.URL != s.URL || k.v.Reveal() != ogKey || u.v != s.URL {
		t.Fatalf("save: %+v %v", st, err)
	}
	if got := g.State(context.Background()); got != st {
		t.Fatalf("state %+v", got)
	}
	st, err = g.Remove(context.Background())
	if err != nil || st.Configured || k.ok || u.ok {
		t.Fatalf("remove: %+v %v", st, err)
	}
}

func TestOwnGraphSaveRechecksAndStoresNothingOnFailure(t *testing.T) {
	s, _ := ogServer(t, okList)
	k, u := &memKey{}, &memURL{}
	g := NewOwnGraph(k, u, nil)
	_, err := g.Save(context.Background(), s.URL, "wrong")
	if ErrorCode(err) != CodeKeyRejected || k.ok || u.ok {
		t.Fatalf("err=%v key=%v url=%v", err, k.ok, u.ok)
	}
}

func TestOwnGraphStorageRollback(t *testing.T) {
	pass := func(context.Context, string, config.Secret) TestResult { return TestResult{OK: true} }
	ctx := context.Background()

	// URL write fails: old key restored.
	k, u := &memKey{v: "old", ok: true}, &memURL{v: "https://old.example", ok: true, failSet: true}
	g := NewOwnGraph(k, u, pass)
	_, err := g.Save(ctx, "https://new.example", "new")
	if !errors.Is(err, ErrStorage) || ErrorCode(err) != "storage_failed" || k.v != "old" || u.v != "https://old.example" {
		t.Fatalf("save rollback: %v key=%q url=%q", err, k.v.Reveal(), u.v)
	}
	// URL write fails with no previous key: key removed.
	k, u = &memKey{}, &memURL{failSet: true}
	if _, err = NewOwnGraph(k, u, pass).Save(ctx, "https://new.example", "new"); !errors.Is(err, ErrStorage) || k.ok {
		t.Fatalf("fresh rollback: %v key=%v", err, k.ok)
	}
	// Key write fails: nothing changed.
	k, u = &memKey{failPut: true}, &memURL{}
	if _, err = NewOwnGraph(k, u, pass).Save(ctx, "https://new.example", "new"); !errors.Is(err, ErrStorage) || u.ok {
		t.Fatalf("put failure: %v", err)
	}
	// Remove: URL clear fails, key restored.
	k, u = &memKey{v: "old", ok: true}, &memURL{v: "https://old.example", ok: true, failClr: true}
	st, err := NewOwnGraph(k, u, pass).Remove(ctx)
	if !errors.Is(err, ErrStorage) || k.v != "old" || !st.Configured {
		t.Fatalf("remove rollback: %v key=%q %+v", err, k.v.Reveal(), st)
	}
	// Remove: key delete fails, nothing changed.
	k, u = &memKey{v: "old", ok: true, failDel: true}, &memURL{v: "https://old.example", ok: true}
	if _, err = NewOwnGraph(k, u, pass).Remove(ctx); !errors.Is(err, ErrStorage) || !u.ok {
		t.Fatalf("remove del failure: %v", err)
	}
}

func TestOwnGraphNeverLeaksKey(t *testing.T) {
	s, _ := ogServer(t, okList)
	g := NewOwnGraph(&memKey{}, &memURL{}, nil)
	st, err := g.Save(context.Background(), s.URL, ogKey)
	if err != nil {
		t.Fatal(err)
	}
	k := config.Secret(ogKey)
	for _, out := range []string{fmt.Sprintf("%+v %v %#v", st, err, st), fmt.Sprint(k), fmt.Sprintf("%#v", k)} {
		if strings.Contains(out, ogKey) {
			t.Fatalf("key leaked: %s", out)
		}
	}
	_, err = g.Save(context.Background(), s.URL, "bad-"+ogKey)
	if err == nil || strings.Contains(err.Error(), ogKey) {
		t.Fatalf("error: %v", err)
	}
}
