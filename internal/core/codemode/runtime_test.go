package codemode

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

// echo returns its input as text; "fail" fails and "big" returns 1 KiB.
var echo = CallerFunc(func(ctx context.Context, name string, input json.RawMessage) (string, bool, error) {
	switch name {
	case "fail":
		return "it broke", true, nil
	case "oops":
		return "", false, errors.New("transport down")
	case "big":
		return strings.Repeat("x", 1024), false, nil
	case "slow":
		<-ctx.Done()
		return "", false, ctx.Err()
	}
	return string(input), false, nil
})

func exec(t *testing.T, src string, lim Limits) Result {
	t.Helper()
	return Run(context.Background(), src, []string{"echo", "fail", "oops", "big", "slow"}, echo, lim)
}

func TestReturnValue(t *testing.T) {
	for src, want := range map[string]string{
		`return 1 + 2`:                       `3`,
		`const a = 2; a * 21`:                `42`,
		`const x = {a: [1, 2]}; x`:           `{"a":[1,2]}`,
		`let y = 1`:                          `null`,
		`undefined`:                          `null`,
		"const s = 'hi';\n`${s} there`":      `"hi there"`,
		`if (true) { 5 }`:                    `null`,
		`return await Promise.resolve("ok")`: `"ok"`,
	} {
		res := exec(t, src, Limits{})
		if res.Error != nil || string(res.Value) != want {
			t.Errorf("%q: value %s err %v, want %s", src, res.Value, res.Error, want)
		}
	}
}

func TestToolCallsAndConsole(t *testing.T) {
	res := exec(t, `
const a = await tools.echo({n: 1})
console.log("got", a.n)
console.warn({w: true})
const b = await tools.echo({n: a.n + 1})
return b.n`, Limits{})
	if res.Error != nil || string(res.Value) != "2" {
		t.Fatalf("res = %+v", res)
	}
	if strings.Join(res.Console, "|") != `got 1|warn: {"w":true}` {
		t.Fatalf("console = %q", res.Console)
	}
	if len(res.ToolCalls) != 2 || res.ToolCalls[1].Status != "completed" {
		t.Fatalf("calls = %+v", res.ToolCalls)
	}
}

func TestToolErrorsReject(t *testing.T) {
	res := exec(t, `try { await tools.fail({}) } catch (e) { return String(e.message) }`, Limits{})
	if res.Error != nil || !strings.Contains(string(res.Value), "it broke") {
		t.Fatalf("caught: %+v", res)
	}
	res = exec(t, `await tools.oops({})`, Limits{})
	if res.Error == nil || res.Error.Kind != KindRuntime || !strings.Contains(res.Error.Message, "transport down") {
		t.Fatalf("uncaught: %+v", res.Error)
	}
	if res.ToolCalls[0].Status != "error" {
		t.Fatalf("calls = %+v", res.ToolCalls)
	}
}

func TestNoHostAccess(t *testing.T) {
	for _, name := range []string{"require", "setTimeout", "setInterval", "process", "fetch", "module"} {
		res := exec(t, `typeof `+name, Limits{})
		if string(res.Value) != `"undefined"` {
			t.Errorf("%s is %s", name, res.Value)
		}
	}
}

func TestToolCallLimit(t *testing.T) {
	res := exec(t, `for (let i = 0; i < 5; i++) await tools.echo({i}); return "done"`, Limits{MaxToolCalls: 3})
	if res.Error == nil || res.Error.Kind != KindToolLimit {
		t.Fatalf("err = %+v", res.Error)
	}
	if len(res.ToolCalls) != 3 {
		t.Fatalf("calls run = %d, want 3", len(res.ToolCalls))
	}
	// The limit holds even when the program catches the error.
	res = exec(t, `try { for (;;) await tools.echo({}) } catch (e) {} return 1`, Limits{MaxToolCalls: 2})
	if res.Error == nil || res.Error.Kind != KindToolLimit {
		t.Fatalf("caught limit: %+v", res)
	}
}

func TestTimeout(t *testing.T) {
	start := time.Now()
	res := exec(t, `while (true) {}`, Limits{Timeout: 100 * time.Millisecond})
	if res.Error == nil || res.Error.Kind != KindTimeout || time.Since(start) > 3*time.Second {
		t.Fatalf("err = %+v after %v", res.Error, time.Since(start))
	}
	res = exec(t, `await tools.slow({})`, Limits{Timeout: 100 * time.Millisecond})
	if res.Error == nil || res.Error.Kind != KindTimeout {
		t.Fatalf("slow tool: %+v", res.Error)
	}
}

func TestCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	res := Run(ctx, `while (true) {}`, nil, echo, Limits{})
	if res.Error == nil || res.Error.Kind != KindCancelled {
		t.Fatalf("err = %+v", res.Error)
	}
}

func TestOutputLimit(t *testing.T) {
	res := exec(t, `for (let i = 0; i < 10; i++) await tools.big({}); return 1`, Limits{MaxOutputBytes: 3000})
	if res.Error == nil || res.Error.Kind != KindOutputLimit {
		t.Fatalf("err = %+v", res.Error)
	}
	res = exec(t, `"y".repeat(5000)`, Limits{MaxOutputBytes: 3000})
	if res.Error == nil || res.Error.Kind != KindOutputLimit {
		t.Fatalf("value: %+v", res.Error)
	}
}

func TestErrorLocations(t *testing.T) {
	res := exec(t, "const a = 1\nconst b = a.c.d", Limits{})
	if res.Error == nil || res.Error.Kind != KindRuntime || res.Error.Line != 2 {
		t.Fatalf("runtime: %+v", res.Error)
	}
	res = exec(t, "const a = 1\nthrow new Error('bad thing')", Limits{})
	if res.Error == nil || res.Error.Line != 2 || !strings.Contains(res.Error.Message, "bad thing") {
		t.Fatalf("throw: %+v", res.Error)
	}
	res = exec(t, "const a = 1\nconst = 3", Limits{})
	if res.Error == nil || res.Error.Kind != KindSyntax || res.Error.Line != 2 {
		t.Fatalf("syntax: %+v", res.Error)
	}
	res = exec(t, "x(", Limits{})
	if res.Error == nil || res.Error.Kind != KindSyntax || res.Error.Line < 1 {
		t.Fatalf("syntax line 1: %+v", res.Error)
	}
}

func TestFreshRuntimePerRun(t *testing.T) {
	exec(t, `globalThis.leak = 1`, Limits{})
	if res := exec(t, `typeof leak`, Limits{}); string(res.Value) != `"undefined"` {
		t.Fatalf("state leaked: %s", res.Value)
	}
}
