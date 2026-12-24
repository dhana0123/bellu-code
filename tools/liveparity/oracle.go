package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// Oracle runs OpenCode from source (Ref) with Bun as the reference side of a parity case.
type Oracle struct {
	Ref string // OpenCode checkout, default /home/ubuntu/opencode-ref
	Bun string // bun binary, default "bun" from PATH
	// Script overrides the oracle script path; default is oracle/run.ts next to this file.
	Script string
}

// OracleInput is one prompt run through the oracle.
type OracleInput struct {
	ProviderID string
	ModelID    string
	Prompt     string
	BaseURL    string // provider base URL, normally the Recording_Proxy side URL
	Workdir    string // session directory and cwd of the CLI
	// KeyEnv names the env var holding the provider key. The key value is passed only
	// through the environment and referenced as {env:KeyEnv} in the OpenCode config.
	KeyEnv  string
	Package string            // optional provider package, e.g. aisdk:@ai-sdk/openai-compatible
	Variant string            // optional OpenCode variant, sent as --model provider/model#variant
	Env     map[string]string // extra env for the script; KeyEnv may be set here
}

// OracleOutput is what the oracle script reported. Stderr has key values removed.
type OracleOutput struct {
	Events   []json.RawMessage `json:"events"`
	Text     string            `json:"text"`
	ExitCode int               `json:"exitCode"`
	Stderr   string            `json:"stderr"`
}

const defaultOracleRef = "/home/ubuntu/opencode-ref"

func defaultOracleScript() string {
	if _, file, _, ok := runtime.Caller(0); ok {
		return filepath.Join(filepath.Dir(file), "oracle", "run.ts")
	}
	return filepath.Join("tools", "liveparity", "oracle", "run.ts")
}

// oracleArgs builds the script command line. No secret value appears in it.
func (o Oracle) oracleArgs(in OracleInput, home string) []string {
	ref := o.Ref
	if ref == "" {
		ref = defaultOracleRef
	}
	script := o.Script
	if script == "" {
		script = defaultOracleScript()
	}
	args := []string{script,
		"--ref", ref,
		"--home", home,
		"--workdir", in.Workdir,
		"--provider", in.ProviderID,
		"--model", in.ModelID,
		"--base-url", in.BaseURL,
		"--key-env", in.KeyEnv,
		"--prompt", in.Prompt,
	}
	if in.Package != "" {
		args = append(args, "--package", in.Package)
	}
	if in.Variant != "" {
		args = append(args, "--variant", in.Variant)
	}
	return args
}

// oracleSecrets lists values to scrub: the key and any Env value whose name looks secret.
func oracleSecrets(in OracleInput) []string {
	var out []string
	add := func(v string) {
		if len(v) >= 4 {
			out = append(out, v)
		}
	}
	if v, ok := in.Env[in.KeyEnv]; ok {
		add(v)
	} else if in.KeyEnv != "" {
		add(os.Getenv(in.KeyEnv))
	}
	for k, v := range in.Env {
		if isSecretName(k) {
			add(v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out
}

func isSecretName(k string) bool {
	u := strings.ToUpper(k)
	for _, s := range []string{"KEY", "TOKEN", "SECRET", "PASSWORD"} {
		if strings.Contains(u, s) {
			return true
		}
	}
	return false
}

func scrub(s string, secrets []string) string {
	return redactForms(s, secretForms(secrets))
}

// Run executes the oracle script with bun in Ref, using a fresh temp home that is
// removed afterwards. A non-zero CLI exit is reported in ExitCode, not as an error.
func (o Oracle) Run(ctx context.Context, in OracleInput) (OracleOutput, error) {
	var out OracleOutput
	for name, v := range map[string]string{"ProviderID": in.ProviderID, "ModelID": in.ModelID,
		"Prompt": in.Prompt, "BaseURL": in.BaseURL, "Workdir": in.Workdir, "KeyEnv": in.KeyEnv} {
		if v == "" {
			return out, fmt.Errorf("oracle: %s is required", name)
		}
	}
	bun := o.Bun
	if bun == "" {
		bun = "bun"
	}
	ref := o.Ref
	if ref == "" {
		ref = defaultOracleRef
	}
	home, err := os.MkdirTemp("", "liveparity-oracle-home-")
	if err != nil {
		return out, err
	}
	defer os.RemoveAll(home)

	secrets := oracleSecrets(in)
	cmd := exec.CommandContext(ctx, bun, o.oracleArgs(in, home)...)
	cmd.Dir = ref
	cmd.Env = os.Environ()
	for k, v := range in.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()

	errText := scrub(stderr.String(), secrets)
	line := lastJSONLine(stdout.String())
	if line == "" {
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			return OracleOutput{ExitCode: ee.ExitCode(), Stderr: errText},
				fmt.Errorf("oracle: script exited %d without output: %s", ee.ExitCode(), lastLines(errText, 20))
		}
		if runErr != nil {
			return OracleOutput{Stderr: errText}, fmt.Errorf("oracle: %s", scrub(runErr.Error(), secrets))
		}
		return OracleOutput{Stderr: errText}, errors.New("oracle: script printed no result")
	}
	if err := json.Unmarshal([]byte(scrub(line, secrets)), &out); err != nil {
		return OracleOutput{Stderr: errText}, fmt.Errorf("oracle: decode result: %w", err)
	}
	out.Stderr = scrub(out.Stderr, secrets)
	if errText != "" {
		out.Stderr = strings.Trim(out.Stderr+"\n"+errText, "\n")
	}
	return out, nil
}

func lastJSONLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); strings.HasPrefix(l, "{") {
			return l
		}
	}
	return ""
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
