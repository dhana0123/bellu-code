package sandbox

import (
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// Feature: bellu-scan, Property 52: Sandbox environment and argv hygiene (env, argv)
// **Validates: Requirements 32.2, 32.15, 32.18**
func TestPropertyEnvAndArgvHygiene(t *testing.T) {
	allowed := map[string]bool{"PATH": true, "HOME": true, "TMPDIR": true, "LANG": true, "NO_COLOR": true,
		EnvBSKGKey: true, EnvBSKGURL: true, EnvProxyUnix: true, EnvOffline: true}
	name := rapid.StringMatching(`[A-Z][A-Z0-9_]{0,20}`)
	rapid.Check(t, func(rt *rapid.T) {
		secretish := rapid.SampledFrom([]string{"AWS_SECRET_ACCESS_KEY", "GITHUB_TOKEN", "BELLUD_API_KEY", "DB_PASSWORD", "HTTPS_PROXY", "LD_PRELOAD"})
		parent := rapid.MapOf(rapid.OneOf(name, secretish), rapid.StringMatching(`[A-Za-z0-9+/=_-]{8,40}`)).Draw(rt, "parent")
		key := "sk-" + rapid.StringMatching(`[a-f0-9]{24}`).Draw(rt, "key")
		p := Params{
			Binary: "/bin/bellu-scan", HomeDir: "/run/h", BSKGURL: rapid.SampledFrom([]string{"", "https://bskg.example"}).Draw(rt, "url"),
			BSKGKey: key, Target: "/work/p", Engines: rapid.SliceOf(rapid.SampledFrom([]string{"secrets", "vuln", "code"})).Draw(rt, "eng"),
			ProxySock: rapid.SampledFrom([]string{"", "/run/e.sock"}).Draw(rt, "sock"), Offline: rapid.Bool().Draw(rt, "off"),
			NoOSVFall: rapid.Bool().Draw(rt, "noosv"), Getenv: func(k string) string { return parent[k] },
		}
		env, _ := BuildEnv(p)
		for _, e := range env {
			k, v, _ := strings.Cut(e, "=")
			if !allowed[k] {
				rt.Fatalf("env var %s not on the allow-list", k)
			}
			if k != "PATH" && k != "LANG" {
				for pk, pv := range parent {
					if v == pv && pk != k {
						rt.Fatalf("parent %s leaked as %s", pk, k)
					}
				}
			}
		}
		args, err := BuildArgs(p)
		if err != nil {
			rt.Fatal(err)
		}
		for _, a := range args {
			if strings.Contains(a, key) || strings.Contains(a, "fail-on") {
				rt.Fatalf("argv element %q", a)
			}
		}
		if strings.Contains(p.String(), key) {
			rt.Fatal("Params.String prints the key")
		}
		text := rapid.StringN(0, 60, 200).Draw(rt, "text") + key + rapid.StringN(0, 60, 200).Draw(rt, "tail")
		if strings.Contains(Scrub(text, key), key) {
			rt.Fatal("Scrub left the key")
		}
	})
}

// Feature: bellu-scan, Property 53: Egress proxy allow-list
// **Validates: Requirements 32.3, 32.17**
func TestPropertyProxyAllowList(t *testing.T) {
	const bskg = "bskg.example.com"
	label := rapid.StringMatching(`[a-z]{1,8}`)
	rapid.Check(t, func(rt *rapid.T) {
		osv := rapid.Bool().Draw(rt, "osvFallback")
		hosts := AllowList("https://"+bskg+":8443/api", osv)
		p := &Proxy{allow: map[string]bool{}}
		for _, h := range hosts {
			p.allow[h] = true
		}
		host := rapid.OneOf(
			rapid.SampledFrom([]string{bskg, strings.ToUpper(bskg), bskg + ".", OSVHost, strings.ToUpper(OSVHost), "127.0.0.1", "::1", "[::1]"}),
			rapid.Map(label, func(l string) string { return l + "." + bskg }),
			rapid.Map(label, func(l string) string { return bskg + "." + l }),
			rapid.Map(label, func(l string) string { return l + "." + OSVHost }),
			rapid.Map(label, func(l string) string { return l + ".example" }),
		).Draw(rt, "host")
		port := rapid.OneOf(rapid.Just("443"), rapid.Just(""), rapid.Just("0443"), rapid.Map(rapid.IntRange(0, 65535), func(i int) string { return strconv.Itoa(i) })).Draw(rt, "port")
		authority := host + ":" + port
		if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
			authority = "[" + host + "]:" + port
		}
		_, got := p.Permitted(authority)
		h := strings.ToLower(strings.TrimSuffix(host, "."))
		want := port == "443" && (h == bskg || (osv && h == OSVHost))
		if got != want {
			rt.Fatalf("%q (osv fallback %v) permitted=%v, want %v", authority, osv, got, want)
		}
	})
}
