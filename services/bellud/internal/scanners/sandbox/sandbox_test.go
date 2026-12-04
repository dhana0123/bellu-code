package sandbox

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func sum(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func TestExtractModesAndVerify(t *testing.T) {
	data := []byte("#!/bin/sh\necho hi\n")
	p, err := Extract(filepath.Join(t.TempDir(), "run"), data, sum(data))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		di, _ := os.Stat(filepath.Dir(p))
		fi, _ := os.Stat(p)
		if di.Mode().Perm() != 0o700 || fi.Mode().Perm() != 0o500 {
			t.Fatalf("modes dir=%v file=%v", di.Mode().Perm(), fi.Mode().Perm())
		}
	}
	// Idempotent.
	if p2, err := Extract(filepath.Dir(filepath.Dir(p)), data, sum(data)); err != nil || p2 != p {
		t.Fatalf("reextract %q %v", p2, err)
	}
	if _, err := Extract(t.TempDir(), data, sum([]byte("other"))); err != ErrDigestMismatch {
		t.Fatalf("want mismatch, got %v", err)
	}
	if _, err := Extract(t.TempDir(), data, "zz"); err == nil {
		t.Fatal("malformed digest accepted")
	}
}

func TestExtractReplacesTampered(t *testing.T) {
	data := []byte("good")
	root := t.TempDir()
	p, _ := Extract(root, data, sum(data))
	_ = os.Chmod(p, 0o700)
	_ = os.WriteFile(p, []byte("evil"), 0o700)
	p, err := Extract(root, data, sum(data))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); string(got) != "good" {
		t.Fatalf("tampered file kept: %q", got)
	}
}

func TestResolveWithoutEmbeddedIsUnavailable(t *testing.T) {
	if _, _, ok := Embedded(); ok {
		t.Skip("embedded build")
	}
	if _, err := Resolve("", "", t.TempDir()); err != ErrNoEmbedded {
		t.Fatalf("got %v", err)
	}
	if _, err := Resolve(filepath.Join(t.TempDir(), "missing"), "", t.TempDir()); err == nil {
		t.Fatal("missing configured binary accepted")
	}
}

func TestEnvAllowListHasNoSecrets(t *testing.T) {
	parent := map[string]string{"PATH": "/bin", "AWS_SECRET_ACCESS_KEY": "x", "BELLUD_TOKEN": "y", "LANG": "en_US.UTF-8"}
	p := Params{HomeDir: "/h", BSKGURL: "https://bskg.example", BSKGKey: "k-123", ProxySock: "/run/e.sock",
		Getenv: func(k string) string { return parent[k] }}
	env, warns := BuildEnv(p)
	allowed := map[string]bool{"PATH": true, "HOME": true, "TMPDIR": true, "LANG": true, "NO_COLOR": true,
		EnvBSKGKey: true, EnvBSKGURL: true, EnvProxyUnix: true, EnvOffline: true}
	for _, e := range env {
		k, _, _ := strings.Cut(e, "=")
		if !allowed[k] {
			t.Fatalf("unexpected env %s", k)
		}
	}
	if strings.Contains(strings.Join(env, "\n"), "AWS_SECRET") || len(warns) != 0 {
		t.Fatalf("env=%v warns=%v", env, warns)
	}
	p.BSKGKey = ""
	env, warns = BuildEnv(p)
	if strings.Contains(strings.Join(env, "\n"), EnvBSKGKey) || len(warns) != 1 {
		t.Fatalf("missing key must warn and omit: %v %v", env, warns)
	}
}

func TestArgsNeverCarryKey(t *testing.T) {
	p := Params{Target: "/work/p", Engines: []string{"secrets", "vuln"}, BSKGKey: "k-123", NoOSVFall: true}
	args, err := BuildArgs(p)
	if err != nil {
		t.Fatal(err)
	}
	j := strings.Join(args, " ")
	if strings.Contains(j, "k-123") || strings.Contains(j, "fail-on") || !strings.Contains(j, "--format json") ||
		!strings.Contains(j, "--no-osv-fallback") || args[len(args)-2] != "--" {
		t.Fatalf("args=%v", args)
	}
	if _, err := BuildArgs(Params{Target: "-rf"}); err == nil {
		t.Fatal("relative/dash target accepted")
	}
	if got := Scrub("bad k-123 x", "k-123"); strings.Contains(got, "k-123") {
		t.Fatal(got)
	}
	if strings.Contains(p.String(), "k-123") {
		t.Fatal("key printed")
	}
}

func TestAllowList(t *testing.T) {
	got := AllowList("https://BSKG.Example.com:8443/api", true)
	if len(got) != 2 || got[0] != "bskg.example.com" || got[1] != OSVHost {
		t.Fatalf("%v", got)
	}
	if got := AllowList("https://b.example", false); len(got) != 1 {
		t.Fatalf("%v", got)
	}
}

func connect(t *testing.T, sock, target string) string {
	t.Helper()
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = io.WriteString(c, "CONNECT "+target+" HTTP/1.1\r\nHost: "+target+"\r\n\r\n")
	l, _ := bufio.NewReader(c).ReadString('\n')
	return strings.TrimSpace(l)
}

func TestProxyAllowList(t *testing.T) {
	dialed := []string{}
	fake := func(_ context.Context, a string) (net.Conn, error) {
		dialed = append(dialed, a)
		x, y := net.Pipe()
		_ = y.Close()
		return x, nil
	}
	dir, _ := os.MkdirTemp("", "sbx") // short path for the unix socket limit
	defer os.RemoveAll(dir)
	p, err := startProxy(dir, []string{"bskg.example", OSVHost}, slog.New(slog.NewTextHandler(io.Discard, nil)), fake)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if fi, _ := os.Stat(p.Path); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode %v", fi.Mode().Perm())
	}
	for _, bad := range []string{"evil.example:443", "api.osv.dev:80", "api.osv.dev", "127.0.0.1:443", "[::1]:443", "bskg.example.evil.com:443"} {
		if got := connect(t, p.Path, bad); !strings.Contains(got, "403") {
			t.Fatalf("%s -> %s", bad, got)
		}
	}
	if got := connect(t, p.Path, "API.OSV.DEV:443"); !strings.Contains(got, "200") {
		t.Fatalf("allowed host -> %s", got)
	}
	if len(dialed) != 1 || dialed[0] != "api.osv.dev:443" {
		t.Fatalf("dialed %v", dialed)
	}
}

func TestArgsScanModes(t *testing.T) {
	base := Params{Target: "/work/p", Engines: []string{"code"}}
	join := func(p Params) string {
		a, err := BuildArgs(p)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(a, " ")
	}
	p := base
	p.Incremental, p.Baseline = true, "/b/base.json"
	if j := join(p); !strings.Contains(j, "--incremental") || !strings.Contains(j, "--baseline=/b/base.json") {
		t.Fatalf("args %s", j)
	}
	p = base
	p.Diff = "origin/main"
	if j := join(p); !strings.Contains(j, "--diff=origin/main") {
		t.Fatalf("args %s", j)
	}
	p = base
	p.Staged = true
	if j := join(p); !strings.Contains(j, "--staged") || strings.Contains(j, "--diff") {
		t.Fatalf("args %s", j)
	}
	for _, bad := range []Params{{Target: "/p", Diff: "-x"}, {Target: "/p", Diff: "main", Staged: true}} {
		if _, err := BuildArgs(bad); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
}

func TestCacheHomeIsHomeButNotTmp(t *testing.T) {
	env, _ := BuildEnv(Params{HomeDir: "/scratch", CacheHome: "/cache/x", Getenv: func(string) string { return "" }})
	j := strings.Join(env, "\n")
	if !strings.Contains(j, "HOME=/cache/x") || !strings.Contains(j, "TMPDIR=/scratch") {
		t.Fatalf("env %s", j)
	}
}
func TestArgsGitHistory(t *testing.T) {
	p := Params{Target: "/work/p", Engines: []string{"secrets"}, GitHistory: true}
	a, err := BuildArgs(p)
	if err != nil {
		t.Fatal(err)
	}
	if j := strings.Join(a, " "); !strings.HasSuffix(j, "--git-history -- /work/p") {
		t.Fatalf("args %s", j)
	}
	p.GitHistory = false
	if a, _ := BuildArgs(p); strings.Contains(strings.Join(a, " "), "--git-history") {
		t.Fatalf("args %v", a)
	}
}
