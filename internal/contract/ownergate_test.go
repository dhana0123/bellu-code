package contract_test

import (
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/contract"
	"github.com/dhana0123/bellu-code/internal/server/routes"
)

// registry is the Go handler registry hook. Nil: every stage is Native, so the
// gate needs no per-route fixtures or handlers.
var registry contract.HandlerFor

func TestOwnerGate(t *testing.T) {
	table := routes.MustLoadEmbedded()
	fixtures, err := contract.LoadFixtures("testdata")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range contract.GateViolations(table, fixtures, registry, contract.Options{}) {
		t.Error(v)
	}
}

// The server is one Go process: every route is go-owned (Requirement 12.1).
func TestOwnerGateStage0OnlyGraph(t *testing.T) {
	n := 0
	for _, r := range routes.MustLoadEmbedded().Routes() {
		n++
		if r.Owner != routes.OwnerGo {
			t.Errorf("route not go-owned: %s %s", r.Method, r.Pattern)
		}
	}
	if n == 0 {
		t.Error("expected routes")
	}
}

func TestOwnerGateStageOrder(t *testing.T) {
	for i, s := range contract.Stages {
		if s.Index != i {
			t.Errorf("stage %q index %d != position %d", s.Name, s.Index, i)
		}
		if !s.Promoted {
			t.Errorf("stage %d is not promoted; every route is served by Go", i)
		}
	}
	last := contract.Stages[len(contract.Stages)-1]
	if len(last.Groups) != 1 || last.Groups[0] != "session" {
		t.Errorf("LLM session runtime must be the last stage, got %+v", last)
	}
	// Every route resolves to a stage.
	for _, r := range routes.MustLoadEmbedded().Routes() {
		if _, ok := contract.StageOf(r); !ok {
			t.Errorf("route %s %s (group %s) has no stage", r.Method, r.Pattern, r.Group)
		}
	}
}

func TestGateFailsOnUnpromotedGoRoute(t *testing.T) {
	tbl, err := routes.NewTable([]routes.Route{{Method: "GET", Pattern: "/api/info", Group: "no-such-group", Owner: routes.OwnerGo}})
	if err != nil {
		t.Fatal(err)
	}
	if v := contract.GateViolations(tbl, nil, nil, contract.Options{}); len(v) != 1 {
		t.Errorf("expected 1 violation, got %v", v)
	}
	_ = http.StatusOK
}

// Go must never open the TS SQLite store (bellucode-local.db compat name); session
// data comes from the child API. That rule holds everywhere, including the packages
// below: they may only open Go's own per-workspace store (bellu.db), never the TS
// store. Note the scan below skips these packages entirely, so inside them the rule
// is enforced by review, not by this test. SQLite itself is allowed only in:
//   - the embedded per-workspace SQLite system of record of the three-graph design
//     (Requirement 18): internal/store/sqlite, migrations/sqlite;
//   - the CVE update/adapter packages: internal/cveupdate, internal/cvelocal;
//   - the CCE and correlation store of the three-graph design: internal/cce;
//   - the bellu-wiz-security-platform packages, which share the same per-workspace
//     SQLite file (bellu.db): internal/scanners, internal/findings, internal/issues,
//     internal/posture, internal/runtimeevents, internal/overview, and the read-only
//     security MCP tools in internal/securitymcp. Matching is by prefix, so packages
//     that do not exist yet are covered.
//
// Everywhere else SQLite stays forbidden.
var sqliteAllowed = []string{
	"internal/store/sqlite",
	"migrations/sqlite",
	"internal/cveupdate",
	"internal/cvelocal",
	"internal/cvesource", // audited cve.mode write (Requirement 21.9)
	"internal/cce",
	"internal/core/session", // the session database (bellu.db) of the core server
	// Config_Migrator: opens the old fork SQLite read-only to copy sessions and
	// credentials into bellu.db (Requirement 19.9); legacynames holds the old file name.
	"internal/core/migrate",
	"internal/scanners",
	"internal/findings",
	"internal/issues",
	"internal/posture",
	"internal/runtimeevents",
	"internal/overview",
	"internal/securitymcp",
	// onboarding-and-vuln-sources: the vulnerability lookup cache lives in bellu.db.
	"internal/vulnsource",
	"cmd/bellu/vulnplan.go",
	"cmd/bellu/vulnsetup.go",
}

var sqliteForbidden = regexp.MustCompile(`bellucode-local\.db|bellucode\.db|mattn/go-sqlite3|modernc\.org/sqlite|crawshaw|zombiezen\.com/go/sqlite|ncruces/go-sqlite3|"database/sql"`)

func TestNoSQLiteAccess(t *testing.T) {
	for _, v := range sqliteViolations(t, filepath.Join("..", "..")) {
		t.Error(v)
	}
}

// A package outside the allowlist that imports SQLite must still be reported, while an
// allowed one must not.
func TestNoSQLiteAccessForbiddenPackageFails(t *testing.T) {
	root := t.TempDir()
	src := "package x\n\nimport _ \"modernc.org/sqlite\"\n"
	for _, dir := range []string{"internal/lens", "internal/store/sqlite"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, dir, "x.go"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	v := sqliteViolations(t, root)
	if len(v) != 1 || !strings.Contains(v[0], "lens") {
		t.Errorf("expected exactly one violation in internal/lens, got %v", v)
	}
}

func sqliteViolations(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if n := d.Name(); n == "vendor" || n == "testdata" || n == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		for _, a := range sqliteAllowed {
			if rel == a || strings.HasPrefix(rel, a+"/") {
				return nil
			}
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || strings.HasSuffix(p, "stages.go") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(b), "\n") {
			code := line
			if j := strings.Index(code, "//"); j >= 0 && !strings.Contains(code[:j], `"`) {
				code = code[:j]
			}
			if t := strings.TrimSpace(code); strings.HasPrefix(t, "*") || strings.HasPrefix(t, "/*") {
				continue
			}
			if m := sqliteForbidden.FindString(code); m != "" {
				out = append(out, fmt.Sprintf("%s:%d references %q", p, i+1, m))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
