package codegraph

// Property 36: Failed builds change nothing.
//
// **Validates: Requirements 14.13**
//
// After a completed build, a later build that is cancelled at a random point,
// whose Apply fails, or whose repository is unreadable must leave the graph's
// code entities and relations equal to the last completed build and report
// status failed with a cause.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/graph"
	"github.com/dhana0123/bellu-code/internal/graph/schema/codeschema"
)

// failingApplyEngine fails every Apply without touching the wrapped engine.
type failingApplyEngine struct{ graph.Engine }

type failingIngest struct{ graph.Ingest }

func (e failingApplyEngine) Ingest() graph.Ingest { return failingIngest{e.Engine.Ingest()} }

func (failingIngest) Apply(context.Context, graph.Batch) (graph.Receipt, error) {
	return graph.Receipt{}, errors.New("injected apply failure")
}

// countdownCtx reports context.Canceled from its n-th Err call on.
type countdownCtx struct {
	context.Context
	left atomic.Int64
}

func newCountdownCtx(n int) *countdownCtx {
	c := &countdownCtx{Context: context.Background()}
	c.left.Store(int64(n))
	return c
}

func (c *countdownCtx) Err() error {
	if c.left.Add(-1) < 0 {
		return context.Canceled
	}
	return nil
}

// codeSnapshot lists every code entity and its outgoing relations as sorted
// lines.
func codeSnapshot(ctx context.Context, t *rapid.T, eng graph.Engine) []string {
	q := eng.Query()
	var lines []string
	for _, kind := range []string{codeschema.KindFile, codeschema.KindSymbol, codeschema.KindCommunity} {
		cursor := ""
		for {
			page, err := q.Find(ctx, graph.FindQuery{Type: kind, Paging: graph.Paging{PageSize: graph.MaxPageSize, Cursor: cursor}})
			if err != nil {
				t.Fatalf("find %s: %v", kind, err)
			}
			for _, e := range page.Items {
				lines = append(lines, fmt.Sprintf("E|%s|%s|%s|%v|%v", e.ID, e.Type, e.Label, e.Attributes, e.Annotations))
				ecur := ""
				for {
					ep, err := q.Neighbors(ctx, e.ID, graph.NeighborOpts{Direction: graph.DirOut, Paging: graph.Paging{PageSize: graph.MaxPageSize, Cursor: ecur}})
					if err != nil {
						t.Fatalf("neighbors %s: %v", e.ID, err)
					}
					for _, ed := range ep.Items {
						lines = append(lines, fmt.Sprintf("R|%s|%s|%s|%s|%s|%s", ed.From, ed.Type, ed.To, ed.Evidence, ed.Confidence, ed.ObservedAt))
					}
					if ep.NextCursor == "" {
						break
					}
					ecur = ep.NextCursor
				}
			}
			if page.NextCursor == "" {
				break
			}
			cursor = page.NextCursor
		}
	}
	sort.Strings(lines)
	return lines
}

func TestFailedBuildsChangeNothingProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		repo := genRepoGen(genRepoOpts{Junk: true, MaxFiles: 4}).Draw(t, "repo")
		dir, err := os.MkdirTemp("", "codegraph-fail")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(dir)
		data, err := os.MkdirTemp("", "codegraph-fail-data")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(data)
		if err := repo.Write(dir); err != nil {
			t.Fatal(err)
		}
		eng, err := graph.Open(context.Background(), graph.Config{
			Enabled: true, Dir: filepath.Join(data, "g"),
			Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
		})
		if err != nil {
			t.Fatal(err)
		}
		defer eng.Close(context.Background())

		bg := context.Background()
		if _, err := Build(bg, eng, BuildRequest{Root: dir}); err != nil {
			t.Fatalf("completed build: %v", err)
		}
		want := codeSnapshot(bg, t, eng)
		if len(want) == 0 {
			t.Fatal("completed build left no code entities")
		}

		for round, rounds := 0, rapid.IntRange(1, 3).Draw(t, "rounds"); round < rounds; round++ {
			// Change the tree so that a build that got through would differ.
			paths := repo.ValidPaths()
			if len(paths) > 1 && rapid.Bool().Draw(t, "delete") {
				p := rapid.SampledFrom(paths).Draw(t, "deleted")
				_ = os.Remove(filepath.Join(dir, filepath.FromSlash(p)))
			}
			extra := filepath.Join(dir, fmt.Sprintf("extra%d.py", round))
			if err := os.WriteFile(extra, []byte(fmt.Sprintf("def extra%d():\n    pass\n", round)), 0o644); err != nil {
				t.Fatal(err)
			}

			mode := rapid.SampledFrom([]string{"cancel", "apply", "root"}).Draw(t, "mode")
			var (
				rep BuildReport
				err error
			)
			switch mode {
			case "cancel":
				n := rapid.IntRange(0, 3*len(repo.AllPaths())+8).Draw(t, "cancelAfter")
				rep, err = Build(newCountdownCtx(n), eng, BuildRequest{Root: dir})
				if err == nil {
					// The build finished before the cancel point: it is a
					// completed build and becomes the new reference.
					want = codeSnapshot(bg, t, eng)
					continue
				}
			case "apply":
				rep, err = Build(bg, failingApplyEngine{eng}, BuildRequest{Root: dir})
			case "root":
				rep, err = Build(bg, eng, BuildRequest{Root: filepath.Join(dir, "missing")})
			}
			if err == nil {
				t.Fatalf("%s: build succeeded, want failure", mode)
			}
			if rep.Status != StatusFailed || strings.TrimSpace(rep.Cause) == "" {
				t.Fatalf("%s: report status=%q cause=%q", mode, rep.Status, rep.Cause)
			}
			if rep.Entities != 0 || rep.Relations != 0 || rep.Retired != 0 {
				t.Fatalf("%s: failed report counts %+v", mode, rep)
			}
			got := codeSnapshot(bg, t, eng)
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Fatalf("%s: graph changed by failed build\n got %d lines, want %d", mode, len(got), len(want))
			}
		}
	})
}
