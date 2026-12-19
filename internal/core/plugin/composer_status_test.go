package plugin

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"pgregory.net/rapid"
)

// Feature: skills-mcp-context-composer-parity, Property 54: Composer status
// aggregation enforces the timeout and per-plugin caps
// Validates: Requirements 30.2, 30.3, 30.4
func TestComposerStatusAggregationProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		type spec struct {
			late, fail bool
			items      []StatusItem
		}
		n := rapid.IntRange(0, 6).Draw(t, "plugins")
		specs := map[string]spec{}
		var srcs []statusSource
		for i := 0; i < n; i++ {
			name := string(rune('a'+i)) + "-plugin"
			sp := spec{late: rapid.Bool().Draw(t, "late"), fail: rapid.Bool().Draw(t, "fail")}
			for j, k := 0, rapid.IntRange(0, 8).Draw(t, "n"); j < k; j++ {
				sp.items = append(sp.items, StatusItem{
					ID:       rapid.StringMatching(`[a-z]{1,5}`).Draw(t, "id"),
					Text:     rapid.String().Draw(t, "text"),
					Severity: rapid.SampledFrom([]string{"info", "warning", "error"}).Draw(t, "sev"),
				})
			}
			specs[name] = sp
			srcs = append(srcs, statusSource{name: name, fetch: func(ctx context.Context) ([]StatusItem, error) {
				if sp.late {
					<-ctx.Done() // simulates an answer after the timeout
					return sp.items, nil
				}
				if sp.fail {
					return nil, errors.New("boom")
				}
				return sp.items, nil
			}})
		}
		got := aggregateStatus(context.Background(), 5*time.Millisecond, srcs, func(string, ...any) {})
		perPlugin := map[string]int{}
		for _, it := range got {
			sp, ok := specs[it.Plugin]
			if !ok || sp.late || sp.fail {
				t.Fatalf("item from excluded or unknown plugin %q", it.Plugin)
			}
			if len([]rune(it.Text)) > 40 {
				t.Fatalf("text too long: %q", it.Text)
			}
			perPlugin[it.Plugin]++
		}
		for name, sp := range specs {
			want := 0
			if !sp.late && !sp.fail {
				want = min(len(sp.items), 3)
			}
			if perPlugin[name] != want {
				t.Fatalf("plugin %s: %d items, want %d", name, perPlugin[name], want)
			}
		}
	})
}

func TestComposerStatusRPC(t *testing.T) {
	m, _ := newManager(t)
	m.Apply(map[string]config.Plugin{"on": fake("composer"), "off": fake("composer-bad"), "ok": fake("ok")})
	waitFor(t, m, "on", StateRunning)
	waitFor(t, m, "off", StateRunning)
	waitFor(t, m, "ok", StateRunning)
	got := m.ComposerStatus(context.Background(), "ses_1", "/work")
	if len(got) != ComposerStatusMaxItems {
		t.Fatalf("items = %+v", got)
	}
	for _, it := range got {
		if it.Plugin != "on" || it.Severity != "warning" || len([]rune(it.Text)) != 40 || !strings.HasPrefix(it.Text, "ses_1@/work") {
			t.Fatalf("item = %+v", it)
		}
	}
	m.Apply(nil)
	if got := m.ComposerStatus(context.Background(), "ses_1", "/work"); len(got) != 0 {
		t.Fatalf("after stop: %+v", got)
	}
}
