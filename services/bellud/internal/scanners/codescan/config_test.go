package codescan

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func envOf(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func load(t *testing.T, m map[string]string) (Options, string, error) {
	t.Helper()
	var buf bytes.Buffer
	o, err := LoadOptions(envOf(m), slog.New(slog.NewTextHandler(&buf, nil)))
	return o, buf.String(), err
}

func TestLoadOptionsDefaults(t *testing.T) {
	t.Setenv("BELLU_FOXGUARD_PATH", "")
	o, logs, err := load(t, nil)
	if err != nil || logs != "" {
		t.Fatalf("err=%v logs=%q", err, logs)
	}
	if o.FoxguardTimeout != 600*time.Second || o.MaxSARIFBytes != 64<<20 || o.MaxFileBytes != 1<<20 ||
		o.MaxFindings != 10000 || o.VerifierEnabled || o.VerifierBatch != 10 || o.VerifierSteps != 12 ||
		o.VerifierLLMLimit != time.Minute || o.Budget.MaxCostUSD != 50 || o.Budget.MaxInputTokens != 5000000 ||
		o.Budget.MaxOutputTokens != 1000000 || o.Budget.MaxFindingsChecked != 1000 ||
		o.Budget.MaxWallClock != time.Hour || o.Concurrency != 1 || len(o.EnvAllowlist) != 4 {
		t.Fatalf("defaults wrong: %+v", o)
	}
}

func TestLoadOptionsValid(t *testing.T) {
	t.Setenv("BELLU_FOXGUARD_PATH", "")
	bin := filepath.Join(t.TempDir(), "fg")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	o, logs, err := load(t, map[string]string{
		"BELLUCODE_CODE_SCAN_FOXGUARD_PATH":          bin,
		"BELLUCODE_CODE_SCAN_FOXGUARD_TIMEOUT_S":     "3600",
		"BELLUCODE_CODE_SCAN_VERIFIER_ENABLED":       "true",
		"BELLUCODE_CODE_SCAN_BUDGET_MAX_COST_USD":    "0.5",
		"BELLUCODE_CODE_SCAN_FOXGUARD_ENV_ALLOWLIST": "LANG, TZ",
		"BELLUCODE_CODE_SCAN_CONCURRENCY":            "4",
	})
	if err != nil || logs != "" {
		t.Fatalf("err=%v logs=%q", err, logs)
	}
	if o.FoxguardPath != bin || o.FoxguardTimeout != time.Hour || !o.VerifierEnabled ||
		o.Budget.MaxCostUSD != 0.5 || len(o.EnvAllowlist) != 2 || o.Concurrency != 4 {
		t.Fatalf("%+v", o)
	}
}

func TestLoadOptionsInvalidKeysUseDefault(t *testing.T) {
	t.Setenv("BELLU_FOXGUARD_PATH", "")
	cases := map[string]string{
		"foxguard_path":                "/nonexistent/foxguard",
		"foxguard_timeout_s":           "0",
		"max_sarif_bytes":              "1",
		"max_file_bytes":               "104857601",
		"max_findings":                 "100001",
		"max_files":                    "0",
		"verifier_enabled":             "maybe",
		"verifier_batch_size":          "101",
		"verifier_step_limit":          "x",
		"verifier_llm_timeout_s":       "3601",
		"budget_max_cost_usd":          "0",
		"budget_max_input_tokens":      "1000000001",
		"budget_max_output_tokens":     "-1",
		"budget_max_findings_reviewed": "0",
		"budget_max_wall_clock_s":      "86401",
		"foxguard_env_allowlist":       "LANG,AWS_REGION",
	}
	for k, v := range cases {
		o, logs, err := load(t, map[string]string{"BELLUCODE_CODE_SCAN_" + strings.ToUpper(k): v})
		if err != nil {
			t.Errorf("%s: %v", k, err)
		}
		if n := strings.Count(logs, "\n"); n != 1 || !strings.Contains(logs, "code_scan."+k) {
			t.Errorf("%s: want one log naming the key, got %q", k, logs)
		}
		if d, _, _ := load(t, nil); !sameOptions(o, d) {
			t.Errorf("%s: default not used: %+v", k, o)
		}
	}
}

func sameOptions(a, b Options) bool {
	return a.FoxguardPath == b.FoxguardPath && a.FoxguardTimeout == b.FoxguardTimeout &&
		a.MaxSARIFBytes == b.MaxSARIFBytes && a.MaxFileBytes == b.MaxFileBytes &&
		a.MaxFindings == b.MaxFindings && a.MaxFiles == b.MaxFiles &&
		a.VerifierEnabled == b.VerifierEnabled && a.VerifierBatch == b.VerifierBatch &&
		a.VerifierSteps == b.VerifierSteps && a.VerifierLLMLimit == b.VerifierLLMLimit &&
		a.Budget == b.Budget && strings.Join(a.EnvAllowlist, ",") == strings.Join(b.EnvAllowlist, ",") &&
		a.Concurrency == b.Concurrency
}

func TestLoadOptionsConcurrencyFailsStartup(t *testing.T) {
	for _, v := range []string{"0", "-1", "abc", "1.5"} {
		if _, _, err := load(t, map[string]string{"BELLUCODE_CODE_SCAN_CONCURRENCY": v}); err == nil {
			t.Errorf("%q accepted", v)
		}
	}
}

func TestAllowlistRejectsSensitiveNames(t *testing.T) {
	for _, n := range []string{"API_KEY", "my_token", "DB_Secret", "PASSWORD", "AWS_PROFILE", "google_x",
		"AZURE_X", "BELLU_FOO", "BELLUCODE_X", "http_proxy", "HTTPS_PROXY", "all_proxy", "NO_PROXY", "bad name"} {
		_, logs, err := load(t, map[string]string{"BELLUCODE_CODE_SCAN_FOXGUARD_ENV_ALLOWLIST": "LANG," + n})
		if err != nil || !strings.Contains(logs, "code_scan.foxguard_env_allowlist") {
			t.Errorf("%q not rejected: %q", n, logs)
		}
	}
}

func TestFoxguardPathFallbackEnv(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "fg")
	if err := os.WriteFile(bin, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BELLU_FOXGUARD_PATH", bin)
	o, _, _ := load(t, nil)
	if o.FoxguardPath != bin {
		t.Fatalf("got %q", o.FoxguardPath)
	}
}
