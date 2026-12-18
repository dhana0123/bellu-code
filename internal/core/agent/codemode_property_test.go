package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// Feature: bellu-codemode-worktree-background, Property 1: Wrapped tool calls inside Codemode match direct Toolbox calls
//
// **Validates: Requirements 1.4, 2.6, 2.7**
func TestProperty1CodemodeMatchesDirectCalls(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		id := rapid.IntRange(-1000, 1000).Draw(t, "id")
		action := rapid.SampledFrom([]string{config.ActionAllow, config.ActionDeny}).Draw(t, "action")
		perms := config.Permissions{tool.CodemodeName: {Action: config.ActionAllow}, "db_lookup": {Action: action}}
		lk := &lookup{name: "db_lookup"}
		pm := permission.New(nil, perms)
		box := &agent.Toolbox{Permissions: pm}
		cm := &agent.Codemode{Box: box}
		box.Source = func() []tool.Tool { return []tool.Tool{tool.NewCodemode(cm)} }
		box.Wrapped = func() []tool.Tool { return []tool.Tool{lk} }
		ctx := agent.WithCallScope(context.Background(), agent.CallScope{SessionID: "ses_1", Agent: "build"})
		input := json.RawMessage(fmt.Sprintf(`{"id":%d}`, id))

		direct, derr := box.Run(ctx, provider.ToolCall{ID: "d1", Name: "db_lookup", Arguments: input}, nil)
		directRuns := lk.runs.Load()

		res, err := cm.RunCodemode(ctx, tool.Call{ID: "c1"}, fmt.Sprintf(
			`try { return {ok: true, v: await tools.db_lookup(%s)} } catch (e) { return {ok: false, m: e.message} }`, input))
		if err != nil || res.Error != nil {
			t.Fatalf("run: %v %+v", err, res.Error)
		}
		if lk.runs.Load()-directRuns != directRuns {
			t.Fatalf("codemode ran the tool %d times, direct %d", lk.runs.Load()-directRuns, directRuns)
		}
		var got struct {
			OK bool
			V  json.RawMessage
			M  string
		}
		if err := json.Unmarshal(res.Value, &got); err != nil {
			t.Fatal(err)
		}
		switch {
		case derr == nil:
			if !got.OK || compact(got.V) != compact(json.RawMessage(direct.Text)) {
				t.Fatalf("direct %q, codemode %+v", direct.Text, got)
			}
		case errors.Is(derr, agent.ErrDenied):
			if got.OK || !strings.Contains(got.M, "permission denied") {
				t.Fatalf("direct denied, codemode %+v", got)
			}
		default:
			t.Fatalf("direct err %v", derr)
		}
	})
}

func compact(b json.RawMessage) string {
	var v any
	if json.Unmarshal(b, &v) != nil {
		return string(b)
	}
	out, _ := json.Marshal(v)
	return string(out)
}
