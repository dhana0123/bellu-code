// Package codemode runs a short JavaScript program that calls tools, so a
// model can chain several tool calls in one step and get back only the
// result. Each run gets its own goja runtime with no module loader, timers,
// filesystem, network or process access: the program reaches the outside
// world only through the tools it is given.
package codemode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"
)

// Default limits of one run.
const (
	DefaultTimeout        = 30 * time.Second
	DefaultMaxToolCalls   = 50
	DefaultMaxOutputBytes = 256 * 1024
)

// Error kinds of a failed run.
const (
	KindRuntime     = "runtime"
	KindSyntax      = "syntax"
	KindTimeout     = "timeout"
	KindToolLimit   = "tool_limit"
	KindOutputLimit = "output_limit"
	KindCancelled   = "cancelled"
)

// Limits bound one run. A zero field uses its default.
type Limits struct {
	Timeout        time.Duration
	MaxToolCalls   int
	MaxOutputBytes int
}

func (l Limits) withDefaults() Limits {
	if l.Timeout <= 0 {
		l.Timeout = DefaultTimeout
	}
	if l.MaxToolCalls <= 0 {
		l.MaxToolCalls = DefaultMaxToolCalls
	}
	if l.MaxOutputBytes <= 0 {
		l.MaxOutputBytes = DefaultMaxOutputBytes
	}
	return l
}

// ToolCaller runs one tool call for the program. A returned error, or
// isError, rejects the promise the program awaits.
type ToolCaller interface {
	Call(ctx context.Context, name string, input json.RawMessage) (text string, isError bool, err error)
}

// CallerFunc adapts a function to ToolCaller.
type CallerFunc func(ctx context.Context, name string, input json.RawMessage) (string, bool, error)

// Call implements ToolCaller.
func (f CallerFunc) Call(ctx context.Context, name string, input json.RawMessage) (string, bool, error) {
	return f(ctx, name, input)
}

// ToolCall records one call the program made.
type ToolCall struct {
	Tool   string `json:"tool"`
	Status string `json:"status"` // running, completed or error
}

// RunError describes why a run failed. Line and Column are 1-based and point
// into the program source; they are 0 when unknown.
type RunError struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
	Line    int    `json:"line,omitempty"`
	Column  int    `json:"column,omitempty"`
}

func (e *RunError) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("%s error at line %d, column %d: %s", e.Kind, e.Line, e.Column, e.Message)
	}
	return e.Kind + " error: " + e.Message
}

// Result is the outcome of one run.
type Result struct {
	// Value is the JSON of the returned value, or of the last top-level
	// expression; "null" when there is none.
	Value     json.RawMessage `json:"value"`
	Console   []string        `json:"console,omitempty"`
	ToolCalls []ToolCall      `json:"tool_calls,omitempty"`
	Error     *RunError       `json:"error,omitempty"`
}

// prefix opens the async function the program runs in. It holds no newline,
// so line numbers of the source stay the same.
const prefix = "(async function () {"

// stopErr carries a limit failure out of a tool function.
type stopErr struct{ err *RunError }

func (s stopErr) Error() string { return s.err.Error() }

// Run executes src with the tools of names, each called through caller.
// It returns when the program settles, fails, exceeds a limit or ctx ends.
func Run(ctx context.Context, src string, names []string, caller ToolCaller, lim Limits) Result {
	lim = lim.withDefaults()
	ctx, cancel := context.WithTimeout(ctx, lim.Timeout)
	defer cancel()

	body, perr := lastExpressionReturns(src)
	if perr != nil {
		return Result{Value: null(), Error: perr}
	}
	prog, err := goja.Compile("program.js", prefix+body+"\n})()", false)
	if err != nil {
		return Result{Value: null(), Error: syntaxError(err)}
	}

	vm := goja.New()
	vm.SetMaxCallStackSize(512)
	r := &run{vm: vm, ctx: ctx, caller: caller, lim: lim}
	if err := r.install(names); err != nil {
		return Result{Value: null(), Error: &RunError{Kind: KindRuntime, Message: err.Error()}}
	}

	// Interrupt the program when the time limit passes or ctx ends.
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			vm.Interrupt(ctx.Err())
		case <-done:
		}
	}()

	v, err := vm.RunProgram(prog)
	res := Result{Value: null()}
	switch {
	case err != nil:
		res.Error = r.fail(err)
	default:
		res.Value, res.Error = r.settle(v)
	}
	r.mu.Lock()
	res.Console, res.ToolCalls = r.console, r.calls
	r.mu.Unlock()
	return res
}

// settle reads the promise the program's async function returned.
func (r *run) settle(v goja.Value) (json.RawMessage, *RunError) {
	// A limit stops the program even when it caught the error.
	if stop := r.stopped(); stop != nil {
		return null(), stop
	}
	p, ok := v.Export().(*goja.Promise)
	if !ok {
		return null(), &RunError{Kind: KindRuntime, Message: "program did not settle"}
	}
	switch p.State() {
	case goja.PromiseStatePending:
		// Nothing can resolve it later: there is no event loop.
		return null(), &RunError{Kind: KindRuntime, Message: "program awaited something that never settles"}
	case goja.PromiseStateRejected:
		return null(), r.rejected(p.Result())
	}
	val, jerr := toJSON(r.vm, p.Result())
	if jerr != nil {
		return null(), &RunError{Kind: KindRuntime, Message: "result is not JSON: " + jerr.Error()}
	}
	r.mu.Lock()
	over := r.out+len(val) > r.lim.MaxOutputBytes
	r.mu.Unlock()
	if over {
		return null(), &RunError{Kind: KindOutputLimit, Message: fmt.Sprintf("output is larger than %d bytes", r.lim.MaxOutputBytes)}
	}
	return val, nil
}

type run struct {
	vm     *goja.Runtime
	ctx    context.Context
	caller ToolCaller
	lim    Limits

	mu      sync.Mutex
	console []string
	calls   []ToolCall
	out     int       // bytes of tool output and console text so far
	stop    *RunError // the limit that stopped the program
}

// install defines the tools object and console. goja itself offers no
// require, timers or host access, so nothing has to be removed.
func (r *run) install(names []string) error {
	tools := r.vm.NewObject()
	sorted := append([]string(nil), names...)
	sort.Strings(sorted)
	for _, name := range sorted {
		if err := tools.Set(name, r.toolFunc(name)); err != nil {
			return err
		}
	}
	if err := r.vm.Set("tools", tools); err != nil {
		return err
	}
	con := r.vm.NewObject()
	for _, level := range []string{"log", "info", "warn", "error", "debug"} {
		lvl := level
		if err := con.Set(lvl, func(call goja.FunctionCall) goja.Value {
			r.log(lvl, call.Arguments)
			return goja.Undefined()
		}); err != nil {
			return err
		}
	}
	return r.vm.Set("console", con)
}

func (r *run) limit(kind, msg string) {
	r.mu.Lock()
	if r.stop == nil {
		r.stop = &RunError{Kind: kind, Message: msg}
	}
	stop := r.stop
	r.mu.Unlock()
	panic(r.vm.NewGoError(stopErr{stop}))
}

func (r *run) log(level string, args []goja.Value) {
	parts := make([]string, 0, len(args))
	for _, a := range args {
		if s, ok := a.Export().(string); ok {
			parts = append(parts, s)
			continue
		}
		if b, err := toJSON(r.vm, a); err == nil {
			parts = append(parts, string(b))
		} else {
			parts = append(parts, a.String())
		}
	}
	line := strings.Join(parts, " ")
	if level != "log" && level != "info" {
		line = level + ": " + line
	}
	r.mu.Lock()
	r.out += len(line)
	over := r.out > r.lim.MaxOutputBytes
	if !over {
		r.console = append(r.console, line)
	}
	r.mu.Unlock()
	if over {
		r.limit(KindOutputLimit, fmt.Sprintf("output is larger than %d bytes", r.lim.MaxOutputBytes))
	}
}

// toolFunc returns the function the program calls for one tool. It runs the
// call at once and returns a settled promise, so `await` works without an
// event loop. Calls therefore run one after another.
func (r *run) toolFunc(name string) func(goja.FunctionCall) goja.Value {
	return func(call goja.FunctionCall) goja.Value {
		r.mu.Lock()
		if len(r.calls) >= r.lim.MaxToolCalls {
			r.mu.Unlock()
			r.limit(KindToolLimit, fmt.Sprintf("the program made more than %d tool calls", r.lim.MaxToolCalls))
		}
		r.calls = append(r.calls, ToolCall{Tool: name, Status: "running"})
		idx := len(r.calls) - 1
		r.mu.Unlock()

		input := json.RawMessage(`{}`)
		if arg := call.Argument(0); !goja.IsUndefined(arg) && !goja.IsNull(arg) {
			b, err := toJSON(r.vm, arg)
			if err != nil {
				panic(r.vm.NewTypeError("tools.%s: input is not JSON: %v", name, err))
			}
			input = b
		}
		p, resolve, reject := r.vm.NewPromise()
		text, isErr, err := r.caller.Call(r.ctx, name, input)
		status := "completed"
		if err != nil || isErr {
			status = "error"
		}
		r.mu.Lock()
		r.calls[idx].Status = status
		r.out += len(text)
		over := r.out > r.lim.MaxOutputBytes
		r.mu.Unlock()
		if over {
			r.limit(KindOutputLimit, fmt.Sprintf("tool output is larger than %d bytes", r.lim.MaxOutputBytes))
		}
		switch {
		case err != nil:
			_ = reject(r.vm.NewGoError(err))
		case isErr:
			_ = reject(r.vm.NewGoError(errors.New(text)))
		default:
			_ = resolve(resultValue(r.vm, text))
		}
		return r.vm.ToValue(p)
	}
}

// resultValue gives the program a tool's text, decoded when it is a JSON
// object or array.
func resultValue(vm *goja.Runtime, text string) goja.Value {
	t := strings.TrimSpace(text)
	if strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") {
		var v any
		if json.Unmarshal([]byte(t), &v) == nil {
			return vm.ToValue(v)
		}
	}
	return vm.ToValue(text)
}

func (r *run) stopped() *RunError {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stop
}

func (r *run) ctxError() *RunError {
	if errors.Is(r.ctx.Err(), context.DeadlineExceeded) {
		return &RunError{Kind: KindTimeout, Message: fmt.Sprintf("program ran longer than %s", r.lim.Timeout)}
	}
	return &RunError{Kind: KindCancelled, Message: "program was stopped"}
}

// fail maps an error of RunProgram.
func (r *run) fail(err error) *RunError {
	if stop := r.stopped(); stop != nil {
		return stop
	}
	var ie *goja.InterruptedError
	if errors.As(err, &ie) {
		return r.ctxError()
	}
	var ex *goja.Exception
	if errors.As(err, &ex) {
		return locate(&RunError{Kind: KindRuntime, Message: exceptionMessage(ex.Value())}, ex.String())
	}
	return locate(&RunError{Kind: KindRuntime, Message: err.Error()}, err.Error())
}

// rejected maps the rejection value of the program's promise.
func (r *run) rejected(v goja.Value) *RunError {
	if stop := r.stopped(); stop != nil {
		return stop
	}
	if r.ctx.Err() != nil {
		return r.ctxError()
	}
	e := &RunError{Kind: KindRuntime, Message: exceptionMessage(v)}
	if obj, ok := v.(*goja.Object); ok {
		if st := obj.Get("stack"); st != nil && !goja.IsUndefined(st) {
			return locate(e, st.String())
		}
	}
	return e
}

func exceptionMessage(v goja.Value) string {
	if v == nil {
		return "error"
	}
	if obj, ok := v.(*goja.Object); ok {
		if m := obj.Get("message"); m != nil && !goja.IsUndefined(m) {
			name := "Error"
			if n := obj.Get("name"); n != nil && !goja.IsUndefined(n) && n.String() != "GoError" {
				name = n.String()
			}
			return name + ": " + m.String()
		}
	}
	return v.String()
}

var (
	posRe     = regexp.MustCompile(`program\.js:(\d+):(\d+)`)
	linePosRe = regexp.MustCompile(`[Ll]ine (\d+):(\d+)`)
)

// locate fills the first program position found in text, shifted back by
// the prefix on line 1.
func locate(e *RunError, text string) *RunError {
	m := posRe.FindStringSubmatch(text)
	if m == nil {
		m = linePosRe.FindStringSubmatch(text)
	}
	if m == nil {
		return e
	}
	line, _ := strconv.Atoi(m[1])
	col, _ := strconv.Atoi(m[2])
	if line == 1 {
		col -= len(prefix)
		if col < 1 {
			col = 1
		}
	}
	e.Line, e.Column = line, col
	return e
}

func syntaxError(err error) *RunError {
	msg := err.Error()
	if i := strings.LastIndex(msg, ": "); i >= 0 && posRe.MatchString(msg) {
		msg = strings.TrimSpace(posRe.ReplaceAllString(msg, ""))
		msg = strings.TrimLeft(msg, ": ")
	}
	return locate(&RunError{Kind: KindSyntax, Message: msg}, err.Error())
}

// toJSON encodes a program value as JSON; undefined gives null.
func toJSON(vm *goja.Runtime, v goja.Value) (json.RawMessage, error) {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return null(), nil
	}
	if _, isFn := goja.AssertFunction(v); isFn {
		return null(), nil
	}
	b, err := json.Marshal(v.Export())
	if err == nil {
		return b, nil
	}
	// Fall back to the language's own stringify.
	stringify, ok := goja.AssertFunction(vm.Get("JSON").ToObject(vm).Get("stringify"))
	if !ok {
		return nil, err
	}
	s, jerr := stringify(goja.Undefined(), v)
	if jerr != nil || goja.IsUndefined(s) {
		return nil, err
	}
	return json.RawMessage(s.String()), nil
}

func null() json.RawMessage { return json.RawMessage("null") }

// lastExpressionReturns rewrites src so that a final top-level expression
// statement becomes the program's return value. A program that already
// returns, or ends with another statement, is left as is.
func lastExpressionReturns(src string) (string, *RunError) {
	wrapped := prefix + src + "\n})()"
	prog, err := parser.ParseFile(nil, "program.js", wrapped, 0)
	if err != nil {
		return "", syntaxError(err)
	}
	if len(prog.Body) != 1 {
		return src, nil
	}
	es, ok := prog.Body[0].(*ast.ExpressionStatement)
	if !ok {
		return src, nil
	}
	call, ok := es.Expression.(*ast.CallExpression)
	if !ok {
		return src, nil
	}
	lit, ok := call.Callee.(*ast.FunctionLiteral)
	if !ok || lit.Body == nil || len(lit.Body.List) == 0 {
		return src, nil
	}
	last, ok := lit.Body.List[len(lit.Body.List)-1].(*ast.ExpressionStatement)
	if !ok {
		return src, nil
	}
	// Idx values are 1-based offsets into wrapped; shift them into src.
	start := int(last.Expression.Idx0()) - 1 - len(prefix)
	end := int(last.Expression.Idx1()) - 1 - len(prefix)
	if start < 0 || end > len(src) || start >= end {
		return src, nil
	}
	// The AST drops parentheses, so start may sit inside some. Step back
	// over each opening one until the rewrite parses.
	for {
		out := src[:start] + "return (" + src[start:end] + ")" + src[end:]
		if _, err := parser.ParseFile(nil, "program.js", prefix+out+"\n})()", 0); err == nil {
			return out, nil
		}
		i := start - 1
		for i >= 0 && strings.ContainsRune(" \t\r\n", rune(src[i])) {
			i--
		}
		if i < 0 || src[i] != '(' {
			return src, nil
		}
		start = i
	}
}
