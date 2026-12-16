package config_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/bellugraph/facade"
	legacy "github.com/dhana0123/bellu-code/internal/config"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/seek/bskg"
)

func envFn(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestBridgeFeedsCopiedLoaders(t *testing.T) {
	proj := t.TempDir()
	body := `{"server":{"port":5555,"hostname":"0.0.0.0","password":"pw"},"scanner":{"bellu_scan_path":"/opt/bellu-scan"},"bskg":{"url":"https://kg.example.com","api_key":"k-123"}}`
	if err := os.WriteFile(filepath.Join(proj, "bellu.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	snap, err := config.Startup(config.Options{
		Project: proj, Home: t.TempDir(),
		Getenv: envFn(map[string]string{"BELLU_GRAPH_DIR": "/tmp/graph", "BELLU_PORT": "6000"}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}

	c, err := legacy.Load(snap.Getenv())
	if err != nil || c.Port != 6000 || c.Hostname != "0.0.0.0" || c.Password != "pw" {
		t.Fatalf("legacy Load = %+v, %v", c, err)
	}
	g, err := facade.LoadConfig(snap.Getenv(), false)
	if err != nil || g.Dir != "/tmp/graph" {
		t.Fatalf("facade = %+v, %v", g, err)
	}
	b, ok, err := bskg.Load(snap.LookupEnv())
	if err != nil || !ok || b.BaseURL != "https://kg.example.com" {
		t.Fatalf("bskg = %+v ok=%v err=%v", b, ok, err)
	}
	bs, err := legacy.LoadBelluScan(snap.LookupEnv())
	if err != nil || bs.Path != "/opt/bellu-scan" {
		t.Fatalf("belluscan = %+v, %v", bs, err)
	}
}

func TestSnapshotSwapVisibleToView(t *testing.T) {
	get := func(m map[string]string) *config.Resolved {
		r, err := config.Load(config.Options{Home: t.TempDir(), Getenv: envFn(m)})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	snap := config.NewSnapshot(get(map[string]string{"BELLU_PORT": "1111"}))
	g := snap.Getenv()
	if g("BELLU_PORT") != "1111" {
		t.Fatal("first value")
	}
	snap.Store(get(map[string]string{"BELLU_PORT": "2222"}))
	if g("BELLU_PORT") != "2222" {
		t.Fatal("swap not visible")
	}
}

func TestStartupBadConfigExitsOneBeforeListening(t *testing.T) {
	var stderr bytes.Buffer
	_, err := config.Startup(config.Options{
		Home:   t.TempDir(),
		Getenv: envFn(map[string]string{"BELLU_PORT": "abc", "BELLU_BSKG_URL": "ftp://x"}),
	}, &stderr)
	if err == nil {
		t.Fatal("want error")
	}
	out := stderr.String()
	if !strings.Contains(out, "BELLU_PORT") || !strings.Contains(out, "BELLU_BSKG_URL") {
		t.Fatalf("stderr = %q", out)
	}
}
