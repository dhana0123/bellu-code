package belluscan

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/dhana0123/bellu-code/internal/scanners"
	"github.com/dhana0123/bellu-code/internal/vulnsource"
)

func TestResolveVulnParams(t *testing.T) {
	static := Options{BSKGURL: "https://static.example", BSKGKey: func() string { return "s" }, DisableOSVFallback: false}
	t.Run("zero plan keeps options", func(t *testing.T) {
		v := resolveVulnParams(static, vulnsource.Plan{})
		if v.BSKGURL != "https://static.example" || v.NoOSVFallback || v.Basic || v.Key() != "s" || v.CacheKey != "" {
			t.Fatalf("got %+v", v)
		}
	})
	t.Run("basic", func(t *testing.T) {
		v := resolveVulnParams(static, vulnsource.Plan{Kind: vulnsource.KindBasic})
		if v.BSKGURL != "" || v.Key != nil || !v.NoOSVFallback || !v.Basic || v.CacheKey != "" {
			t.Fatalf("got %+v", v)
		}
	})
	for _, k := range []vulnsource.Kind{vulnsource.KindHosted, vulnsource.KindSelfHosted} {
		t.Run(string(k), func(t *testing.T) {
			pl := vulnsource.Plan{Kind: k, Engine: &vulnsource.EngineParams{
				BSKGURL: "https://g.example", Key: func() string { return "k" }, NoOSVFallback: true, CacheKey: string(k)}}
			v := resolveVulnParams(static, pl)
			if v.BSKGURL != "https://g.example" || v.Key() != "k" || !v.NoOSVFallback || v.Basic || v.CacheKey != string(k) {
				t.Fatalf("got %+v", v)
			}
		})
	}
	t.Run("full source without engine is treated as basic", func(t *testing.T) {
		v := resolveVulnParams(static, vulnsource.Plan{Kind: vulnsource.KindHosted})
		if !v.Basic || v.BSKGURL != "" {
			t.Fatalf("got %+v", v)
		}
	})
}

func TestVulnParamsEngines(t *testing.T) {
	basic := vulnParams{Basic: true}
	all := EnginesForKinds([]scanners.Kind{scanners.KindVulnerability, scanners.KindSecret})
	if got, want := basic.engines(all), []string{"sbom", "secrets"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("basic: %v want %v", got, want)
	}
	if got, want := basic.engines([]string{"sbom", "vuln"}), []string{"sbom"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("basic with sbom: %v want %v", got, want)
	}
	if got := basic.engines([]string{"secrets"}); !reflect.DeepEqual(got, []string{"secrets"}) {
		t.Fatalf("no vuln: %v", got)
	}
	if got := (vulnParams{}).engines(all); !reflect.DeepEqual(got, all) {
		t.Fatalf("full: %v", got)
	}
}

func TestCacheHomeKeyedBySource(t *testing.T) {
	c, err := New(Options{Binary: func() (string, error) { return "x", nil }, RunDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	root := "/r"
	plain, _ := c.cacheHome(root, "")
	hosted, _ := c.cacheHome(root, "hosted")
	self, _ := c.cacheHome(root, "self_hosted")
	if plain == hosted || hosted == self || filepath.Dir(hosted) != filepath.Dir(plain) {
		t.Fatalf("homes: %s %s %s", plain, hosted, self)
	}
	if err := c.Forget(root); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{plain, hosted, self} {
		if _, err := os.Stat(d); !os.IsNotExist(err) {
			t.Fatalf("%s not removed", d)
		}
	}
}

func TestEnsureProxyAllowList(t *testing.T) {
	c, err := New(Options{Binary: func() (string, error) { return "x", nil }, RunDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.ensureProxy("https://g.example", true); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.proxy.Permitted("api.osv.dev:443"); !ok {
		t.Fatal("osv should be allowed with fallback")
	}
	if _, err := c.ensureProxy("https://g.example", false); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.proxy.Permitted("api.osv.dev:443"); ok {
		t.Fatal("osv must be dropped without fallback")
	}
	if _, ok := c.proxy.Permitted("g.example:443"); !ok {
		t.Fatal("graph host must stay allowed")
	}
}
