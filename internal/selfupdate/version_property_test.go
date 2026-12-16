package selfupdate

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// ver is a generated semantic version: core triple plus an optional numeric
// prerelease ("-rc.N"), which sorts below the same core without one.
type ver struct {
	major, minor, patch int
	pre                 int // -1 means no prerelease
	v                   bool
	meta                bool
}

func (x ver) String() string {
	s := fmt.Sprintf("%d.%d.%d", x.major, x.minor, x.patch)
	if x.pre >= 0 {
		s += fmt.Sprintf("-rc.%d", x.pre)
	}
	if x.meta {
		s += "+build.7"
	}
	if x.v {
		s = "v" + s
	}
	return s
}

// cmp is an independent oracle for semver ordering over generated versions.
func (x ver) cmp(y ver) int {
	for _, p := range [][2]int{{x.major, y.major}, {x.minor, y.minor}, {x.patch, y.patch}} {
		if p[0] != p[1] {
			if p[0] < p[1] {
				return -1
			}
			return 1
		}
	}
	switch {
	case x.pre == y.pre:
		return 0
	case x.pre < 0:
		return 1
	case y.pre < 0:
		return -1
	case x.pre < y.pre:
		return -1
	default:
		return 1
	}
}

func genVer() *rapid.Generator[ver] {
	return rapid.Custom(func(t *rapid.T) ver {
		return ver{
			major: rapid.IntRange(0, 4).Draw(t, "major"),
			minor: rapid.IntRange(0, 4).Draw(t, "minor"),
			patch: rapid.IntRange(0, 4).Draw(t, "patch"),
			pre:   rapid.IntRange(-1, 3).Draw(t, "pre"),
			v:     rapid.Bool().Draw(t, "v"),
			meta:  rapid.Bool().Draw(t, "meta"),
		}
	})
}

// Feature: bellu-code-clean-rebuild, Property 43: Version comparison
// **Validates: Requirements 18.4**
func TestProperty43_VersionComparison(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		latest := genVer().Draw(t, "latest")
		installed := genVer().Draw(t, "installed")
		wantUpToDate := latest.cmp(installed) <= 0

		if got := !Newer(latest.String(), installed.String()); got != wantUpToDate {
			t.Fatalf("Newer(%s, %s): up to date = %v, want %v", latest, installed, got, wantUpToDate)
		}

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprintf(w, `{"version":%q}`, latest.String())
		}))
		defer srv.Close()

		res, err := Check(context.Background(), CheckOptions{Endpoint: srv.URL, Installed: installed.String()})
		if err != nil {
			t.Fatalf("Check: %v", err)
		}
		if res.Available == wantUpToDate {
			t.Fatalf("latest %s installed %s: Available = %v", latest, installed, res.Available)
		}
		if upToDate := strings.HasPrefix(res.Message(), "up to date"); upToDate != wantUpToDate {
			t.Fatalf("latest %s installed %s: message %q", latest, installed, res.Message())
		}
	})
}
