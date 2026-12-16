package legacyvalues_test

import (
	"context"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/cce"
	"github.com/dhana0123/bellu-code/internal/legacyvalues"
	"github.com/dhana0123/bellu-code/internal/store/sqlite"
	sqlitemigrations "github.com/dhana0123/bellu-code/migrations/sqlite"
	"pgregory.net/rapid"
)

var legacyName = legacyvalues.LegacyCodeGraphName

const ws = cce.WorkspaceID("ws1")

func openStore(t *testing.T) *sqlite.Store {
	t.Helper()
	s, err := sqlite.Open(context.Background(), t.TempDir(), string(ws), sqlite.Options{Migrations: sqlitemigrations.FS})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func temporal() cce.Temporal {
	now := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	return cce.Temporal{RecordedAt: now, ValidFrom: now, ObservedAt: now, SourceRevision: "run:r1"}
}

// Validates: Requirements 14.19
func TestStoredLegacyValuesReadBackAsCode(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	for i, tc := range []struct{ stored, want string }{
		{legacyName + "_extracted", "code_extracted"},
		{legacyName + "_inferred", "code_inferred"},
		{"code_extracted", "code_extracted"},
		{"semantic", "semantic"},
	} {
		rel := cce.Relation{Workspace: ws, Type: "calls", From: "bid:a", To: cce.StableID("bid:" + string(rune('a'+i))),
			State: cce.Hypothesis, Confidence: 0.5, Method: cce.MethodSemantic, Temporal: temporal()}
		res, err := cce.InsertRelation(ctx, s, rel)
		if err != nil {
			t.Fatal(err)
		}
		// Simulate pre-rebuild data by overwriting the stored method directly.
		if _, err := s.DB().Exec(`UPDATE relation SET method = ? WHERE workspace_id = ? AND id = ?`,
			tc.stored, string(ws), string(res.ID)); err != nil {
			t.Fatal(err)
		}
		got, err := cce.ReadRelationsAsOf(ctx, s, cce.AsOfQuery{Workspace: ws, At: temporal().ValidFrom})
		if err != nil {
			t.Fatal(err)
		}
		var found bool
		for _, r := range got {
			if r.ID == res.ID {
				found = true
				if string(r.Method) != tc.want {
					t.Errorf("stored %q read back as %q, want %q", tc.stored, r.Method, tc.want)
				}
			}
		}
		if !found {
			t.Fatalf("relation %d not read back", i)
		}
	}
}

// Validates: Requirements 14.19
func TestWritersEmitOnlyCodeValues(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	for i, m := range []string{legacyName + "_extracted", legacyName + "_inferred"} {
		rel := cce.Relation{Workspace: ws, Type: "calls", From: "bid:a", To: cce.StableID("bid:w" + string(rune('a'+i))),
			State: cce.Hypothesis, Confidence: 0.5, Method: cce.Method(m), Temporal: temporal()}
		if _, err := cce.InsertRelation(ctx, s, rel); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := s.DB().QueryRow("SELECT COUNT(*) FROM relation WHERE method LIKE ?", legacyName+"%").Scan(&n); err != nil || n != 0 {
		t.Fatalf("legacy rows stored: %d err=%v", n, err)
	}
	if err := s.DB().QueryRow(`SELECT COUNT(*) FROM relation WHERE method IN ('code_extracted','code_inferred')`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("code rows: %d err=%v", n, err)
	}
}

// Feature: bellu-code-clean-rebuild, legacy confidence aliases
// **Validates: Requirements 14.19**
func TestMethodProperty(t *testing.T) {
	legacy := map[string]string{legacyName + "_extracted": "code_extracted", legacyName + "_inferred": "code_inferred"}
	gen := rapid.OneOf(
		rapid.SampledFrom([]string{legacyName + "_extracted", legacyName + "_inferred", "code_extracted", "code_inferred", legacyName + "_", "semantic"}),
		rapid.String(),
	)
	rapid.Check(t, func(t *rapid.T) {
		v := gen.Draw(t, "v")
		got := legacyvalues.Method(v)
		if legacyvalues.Method(got) != got {
			t.Fatalf("not idempotent: %q -> %q -> %q", v, got, legacyvalues.Method(got))
		}
		if want, ok := legacy[v]; ok {
			if got != want {
				t.Fatalf("Method(%q)=%q want %q", v, got, want)
			}
		} else if got != v {
			t.Fatalf("non-legacy %q changed to %q", v, got)
		}
	})
}
