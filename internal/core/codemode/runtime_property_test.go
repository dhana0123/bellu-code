package codemode

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"

	"pgregory.net/rapid"
)

// Feature: bellu-codemode-worktree-background, Property 2: Codemode call limit is enforced exactly
//
// **Validates: Requirements 1.6**
func TestProperty2CodemodeCallLimit(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		limit := rapid.IntRange(1, 20).Draw(t, "limit")
		calls := rapid.IntRange(0, 30).Draw(t, "calls")
		catch := rapid.Bool().Draw(t, "catch")
		var ran atomic.Int64
		caller := CallerFunc(func(ctx context.Context, name string, input json.RawMessage) (string, bool, error) {
			ran.Add(1)
			return string(input), false, nil
		})
		body := "await tools.echo({i: i})"
		if catch {
			body = "try { await tools.echo({i: i}) } catch (e) {}"
		}
		src := fmt.Sprintf("for (let i = 0; i < %d; i++) { %s }\nreturn 'done'", calls, body)
		res := Run(context.Background(), src, []string{"echo"}, caller, Limits{MaxToolCalls: limit})
		if calls <= limit {
			if res.Error != nil || string(res.Value) != `"done"` {
				t.Fatalf("calls %d limit %d: %+v", calls, limit, res)
			}
			if int(ran.Load()) != calls || len(res.ToolCalls) != calls {
				t.Fatalf("ran %d recorded %d, want %d", ran.Load(), len(res.ToolCalls), calls)
			}
			return
		}
		if res.Error == nil || res.Error.Kind != KindToolLimit {
			t.Fatalf("calls %d limit %d catch %v: error %+v", calls, limit, catch, res.Error)
		}
		if int(ran.Load()) != limit || len(res.ToolCalls) != limit {
			t.Fatalf("ran %d recorded %d, want exactly %d", ran.Load(), len(res.ToolCalls), limit)
		}
	})
}

// Feature: bellu-codemode-worktree-background, Property 3: Codemode result is the return value or the last expression
//
// **Validates: Requirements 1.3**
func TestProperty3CodemodeResult(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(-1000000, 1000000).Draw(t, "n")
		s := rapid.StringMatching(`[a-zA-Z0-9 ]{0,20}`).Draw(t, "s")
		pre := rapid.IntRange(0, 3).Draw(t, "statements")
		var src string
		for i := 0; i < pre; i++ {
			src += fmt.Sprintf("let v%d = %d;\n", i, i)
		}
		value := map[string]any{"n": n, "s": s, "list": []int{n, pre}}
		lit, _ := json.Marshal(value)
		switch rapid.IntRange(0, 2).Draw(t, "form") {
		case 0:
			src += "return " + string(lit)
		case 1:
			src += "const out = " + string(lit) + ";\nout"
		default:
			src += "(" + string(lit) + ")"
		}
		res := Run(context.Background(), src, nil, CallerFunc(nil), Limits{})
		if res.Error != nil {
			t.Fatalf("%q: %+v", src, res.Error)
		}
		var got, want any
		if err := json.Unmarshal(res.Value, &got); err != nil {
			t.Fatal(err)
		}
		_ = json.Unmarshal(lit, &want)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("%q: got %s want %s", src, res.Value, lit)
		}
	})
}
