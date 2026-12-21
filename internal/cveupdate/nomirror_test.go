package cveupdate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/config"
)

type failTransport struct{ t *testing.T }

func (f failTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.t.Errorf("unexpected network request to %s", r.URL)
	return nil, errors.New("network forbidden")
}

// treeDigest maps every file under dir to its content hash.
func treeDigest(t *testing.T, dir string) map[string][32]byte {
	t.Helper()
	out := map[string][32]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		out[p] = sha256.Sum256(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestUpdateWithoutMirrorMakesNoRequestAndLeavesDataUntouched(t *testing.T) {
	old := http.DefaultTransport
	http.DefaultTransport = failTransport{t}
	defer func() { http.DefaultTransport = old }()

	data := t.TempDir()
	var out, errb bytes.Buffer
	env := CLIEnv{DataDir: data, Stdout: &out, Stderr: &errb}
	// Status creates the workspace database; add an installed snapshot file.
	if err := RunCLI(context.Background(), []string{"status"}, env); err != nil {
		t.Fatal(err)
	}
	cve := filepath.Join(data, "cve")
	if err := os.MkdirAll(cve, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cve, "installed.db"), []byte("installed snapshot"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := treeDigest(t, data)

	for _, args := range [][]string{{"update"}, {"update", "--allow-downgrade"}} {
		err := RunCLI(context.Background(), args, env)
		if !errors.Is(err, ErrNoMirror) || err.Error() != "no CVE mirror host is configured; set cve.mirror_url" {
			t.Fatalf("%v: got %v, want ErrNoMirror", args, err)
		}
	}
	after := treeDigest(t, data)
	if len(before) != len(after) {
		t.Fatalf("files changed: before %d, after %d", len(before), len(after))
	}
	for p, h := range before {
		if after[p] != h {
			t.Errorf("%s was modified", p)
		}
	}
}

func TestUpdateWithExplicitMirrorStillRequestsIt(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.NotFound(w, r)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// The CLI accepts an explicit mirror and a configured one: neither is
	// rejected as "no mirror" (the build here has no pinned keys, so the run
	// stops later, at the verifier).
	env := CLIEnv{DataDir: t.TempDir(), Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}}
	if err := RunCLI(ctx, []string{"update", "--mirror", srv.URL}, env); errors.Is(err, ErrNoMirror) {
		t.Fatalf("explicit mirror rejected: %v", err)
	}
	env.Config = config.CVE{MirrorURL: srv.URL}
	if err := RunCLI(ctx, []string{"update"}, env); errors.Is(err, ErrNoMirror) {
		t.Fatalf("configured mirror rejected: %v", err)
	}

	// The client built from the same settings still sends requests to the mirror.
	c, err := New(Config{MirrorURL: srv.URL, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if resp, err := c.FetchIndex(ctx, ""); err == nil {
		resp.Body.Close()
	}
	if hits.Load() == 0 {
		t.Fatal("explicit mirror received no request")
	}
}
