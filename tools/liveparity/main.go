// Command liveparity runs the same prompt through OpenCode (the oracle) and
// through bellu serve against real providers, records both sides' requests
// with a Recording_Proxy and prints the differences.
//
// Exit code 0: no mismatch, or every case skipped. 1: a mismatch. 2: a tool
// failure (flags, proxy, build, missing bun or OpenCode checkout).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"time"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
}

func run(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("liveparity", flag.ContinueOnError)
	fs.SetOutput(stderr)
	casesFlag := fs.String("cases", "", "comma separated provider/model list; default cases when empty")
	root := fs.String("root", ".", "bellu-code repository root, used to build bellu")
	ref := fs.String("ref", defaultOracleRef, "OpenCode checkout")
	bun := fs.String("bun", "bun", "bun binary")
	binary := fs.String("bellu", "", "built bellu binary; built from --root when empty")
	effort := fs.String("effort", DefaultEffort, "reasoning effort of both sides: sent to bellu as reasoning_effort and to OpenCode as the variant of the same name; off sends off to bellu and no variant to OpenCode")
	timeout := fs.Duration("timeout", 3*time.Minute, "per side timeout")
	fake := fs.Bool("fake", false, "target a local scripted fake provider instead of the real ones; needs no keys, compares request shapes only")
	if err := fs.Parse(args); err != nil {
		return ExitFailure
	}
	cases := DefaultCases
	if *casesFlag != "" {
		var err error
		if cases, err = ParseCases(*casesFlag); err != nil {
			fmt.Fprintln(stderr, "liveparity:", err)
			return ExitFailure
		}
	}
	if *fake {
		// The fake key lives in this function value only, never in the
		// environment of this process; the children get it through their own env.
		real := getenv
		getenv = func(n string) string {
			for _, k := range KeyEnvNames {
				if k == n {
					return FakeKey
				}
			}
			return real(n)
		}
		fmt.Fprintln(stdout, "mode: "+FakeModeHeader)
	}
	var secrets []string
	for _, n := range KeyEnvNames {
		if v := getenv(n); v != "" {
			secrets = append(secrets, v)
		}
	}
	var results []CaseResult
	var runnable []Case
	for _, c := range cases {
		if why := c.SkipReason(getenv); why != "" {
			results = append(results, CaseResult{Case: c, Skipped: why})
		} else {
			runnable = append(runnable, c)
		}
	}
	failed := false
	if len(runnable) > 0 {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		h := &harness{fake: *fake, root: *root, oracle: Oracle{Ref: *ref, Bun: *bun}, binary: *binary, effort: *effort, timeout: *timeout, stderr: stderr}
		if *fake {
			h.fp = NewFakeProvider()
			if err := h.fp.Start(); err != nil {
				fmt.Fprintln(stderr, "liveparity: start fake provider:", err)
				WriteReport(stdout, results, secrets)
				return ExitFailure
			}
			defer h.fp.Close()
		}
		if err := h.preflight(ctx); err != nil {
			fmt.Fprintln(stderr, "liveparity:", redactAll(err.Error(), secrets))
			failed = true
		} else {
			for _, c := range runnable {
				r, err := h.runCase(ctx, c)
				if err != nil {
					fmt.Fprintf(stderr, "liveparity: %s: %s\n", c, redactAll(err.Error(), secrets))
					failed = true
					break
				}
				results = append(results, r)
			}
		}
	}
	WriteReport(stdout, results, secrets)
	return ExitCode(results, failed)
}

// DefaultEffort is the effort both sides run at unless --effort says otherwise.
// Bellu reasons at medium when a prompt names no effort, while OpenCode sends
// only the provider defaults when no variant is chosen (no thinking at all for
// Claude). That product default difference is intentional, so the harness
// names the effort on both sides instead of comparing the two defaults.
const DefaultEffort = "medium"

// OracleVariant is the OpenCode variant for a harness effort: the same name,
// or none for an empty effort or off (OpenCode has no common "off" variant).
func OracleVariant(effort string) string {
	switch effort {
	case "", "off", "none":
		return ""
	}
	return effort
}

func redactAll(s string, secrets []string) string {
	for _, v := range secrets {
		s = strings.ReplaceAll(s, v, redacted)
	}
	return s
}

type harness struct {
	fake    bool
	fp      *FakeProvider
	root    string
	oracle  Oracle
	binary  string
	effort  string
	timeout time.Duration
	stderr  io.Writer
	tmp     string
}

// preflight checks the tools every case needs and builds bellu once.
func (h *harness) preflight(ctx context.Context) error {
	if _, err := exec.LookPath(h.oracle.Bun); err != nil {
		return fmt.Errorf("bun not found: %w", err)
	}
	if st, err := os.Stat(h.oracle.Ref); err != nil || !st.IsDir() {
		return fmt.Errorf("OpenCode checkout %s not found", h.oracle.Ref)
	}
	tmp, err := os.MkdirTemp("", "liveparity-")
	if err != nil {
		return err
	}
	h.tmp = tmp
	if h.binary == "" {
		h.binary = tmp + "/bellu"
		if err := BuildBellu(ctx, h.root, h.binary); err != nil {
			return err
		}
	}
	return nil
}

// runCase records both sides of one case. A failure of one side is reported as
// a rejection of that side; only a failure to start the harness itself is returned.
func (h *harness) runCase(ctx context.Context, c Case) (CaseResult, error) {
	info := Providers[c.Provider]
	res := CaseResult{Case: c}
	target, key := info.Target, ""
	secrets := EnvSecrets(KeyEnvNames...)
	oenv := map[string]string(nil)
	if h.fake && h.fp != nil {
		target, key = h.fp.Target(c.Provider), FakeKey
		secrets = append(secrets, FakeKey)
		oenv = map[string]string{info.KeyEnv: FakeKey} // child process only
	}
	px, err := NewProxy(target, secrets)
	if err != nil {
		return res, err
	}
	if err := px.Start(); err != nil {
		return res, fmt.Errorf("start proxy: %w", err)
	}
	defer px.Close()

	owork, err := os.MkdirTemp(h.tmp, "oracle-")
	if err != nil {
		return res, err
	}
	bwork, err := os.MkdirTemp(h.tmp, "bellu-")
	if err != nil {
		return res, err
	}
	for _, d := range []string{owork, bwork} {
		if err := writeFixture(d); err != nil {
			return res, err
		}
	}
	effort := c.EffortOr(h.effort)
	var notes []Diff
	cctx, cancel := context.WithTimeout(ctx, h.timeout+time.Minute)
	defer cancel()
	out, oerr := h.oracle.Run(cctx, OracleInput{
		ProviderID: c.Provider, ModelID: c.Model, Prompt: Prompt,
		BaseURL: px.BaseURL("oracle"), Workdir: owork, KeyEnv: info.KeyEnv, Package: info.OraclePackage, Variant: OracleVariant(effort), Env: oenv,
	})
	var ee *exec.Error
	if errors.As(oerr, &ee) {
		return res, fmt.Errorf("start oracle: %w", oerr)
	}
	if oerr != nil {
		notes = append(notes, Diff{Field: "oracle failure", Oracle: px.Redact(oerr.Error()), Bellu: "-", Severity: SevNote})
	}
	for _, ev := range out.Events { // OpenCode exits 0 on provider errors
		var e struct {
			Type  string          `json:"type"`
			Error json.RawMessage `json:"error"`
		}
		if json.Unmarshal(ev, &e) == nil && e.Type == "error" {
			notes = append(notes, Diff{Field: "oracle error event", Oracle: px.Redact(string(ev)), Bellu: "-", Severity: SevNote})
			fmt.Fprintf(h.stderr, "liveparity: %s: oracle error event: %s\n", c, px.Redact(string(ev)))
			break
		}
	}
	_, berr := RunBellu(cctx, BelluOptions{
		Root: h.root, Binary: h.binary, Provider: c.Provider, Model: c.Model, Prompt: Prompt,
		Effort: effort, KeyEnv: info.KeyEnv, Key: key, BaseURL: px.BaseURL("bellu"), Fixture: bwork, Timeout: h.timeout,
	})
	if berr != nil {
		notes = append(notes, Diff{Field: "bellu failure", Oracle: "-", Bellu: px.Redact(berr.Error()), Severity: SevNote})
	}
	res.Diffs = append(Compare(c.Model, px.Exchanges("oracle"), px.Exchanges("bellu")), notes...)
	return res, nil
}
