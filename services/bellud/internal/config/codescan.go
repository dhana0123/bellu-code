package config

import (
	"fmt"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// Defaults for the code_scan.* keys.
const (
	DefaultCodeScanTimeoutS         = 600
	DefaultCodeScanMaxSARIFBytes    = 64 << 20
	DefaultCodeScanMaxFileBytes     = 1 << 20
	DefaultCodeScanMaxFindings      = 10000
	DefaultCodeScanMaxFiles         = 100000
	DefaultCodeScanBatchSize        = 10
	DefaultCodeScanStepLimit        = 12
	DefaultCodeScanLLMTimeoutS      = 60
	DefaultCodeScanBudgetCostUSD    = 50.00
	DefaultCodeScanBudgetInTokens   = 5000000
	DefaultCodeScanBudgetOutTokens  = 1000000
	DefaultCodeScanBudgetFindings   = 1000
	DefaultCodeScanBudgetWallClockS = 3600
	DefaultCodeScanConcurrency      = 1
)

// DefaultCodeScanEnvAllowlist is the default code_scan.foxguard_env_allowlist.
var DefaultCodeScanEnvAllowlist = []string{"LANG", "LC_ALL", "TZ", "TMPDIR"}

// CodeScan holds the code_scan.* keys, read from BELLUCODE_CODE_SCAN_<KEY>.
// There is deliberately no key that disables redaction.
type CodeScan struct {
	FoxguardPath        string   // empty means fall through the lookup order
	FoxguardTimeoutS    int      // 1 to 3600
	MaxSARIFBytes       int64    // 1 MiB to 1 GiB
	MaxFileBytes        int64    // 1 KiB to 100 MiB
	MaxFindings         int      // 1 to 100000
	MaxFiles            int      // 1 to 10000000
	VerifierEnabled     bool     // default false
	VerifierBatchSize   int      // 1 to 100
	VerifierStepLimit   int      // 1 to 100
	VerifierLLMTimeoutS int      // 1 to 3600
	BudgetMaxCostUSD    float64  // >0 to 10000
	BudgetMaxInTokens   int64    // 1 to 1e9
	BudgetMaxOutTokens  int64    // 1 to 1e9
	BudgetMaxFindings   int      // 1 to 100000
	BudgetMaxWallClockS int      // 1 to 86400
	EnvAllowlist        []string // names only, validated
	Concurrency         int      // >= 1; invalid fails startup
}

// DefaultCodeScan returns the defaults.
func DefaultCodeScan() CodeScan {
	return CodeScan{
		FoxguardTimeoutS:    DefaultCodeScanTimeoutS,
		MaxSARIFBytes:       DefaultCodeScanMaxSARIFBytes,
		MaxFileBytes:        DefaultCodeScanMaxFileBytes,
		MaxFindings:         DefaultCodeScanMaxFindings,
		MaxFiles:            DefaultCodeScanMaxFiles,
		VerifierBatchSize:   DefaultCodeScanBatchSize,
		VerifierStepLimit:   DefaultCodeScanStepLimit,
		VerifierLLMTimeoutS: DefaultCodeScanLLMTimeoutS,
		BudgetMaxCostUSD:    DefaultCodeScanBudgetCostUSD,
		BudgetMaxInTokens:   DefaultCodeScanBudgetInTokens,
		BudgetMaxOutTokens:  DefaultCodeScanBudgetOutTokens,
		BudgetMaxFindings:   DefaultCodeScanBudgetFindings,
		BudgetMaxWallClockS: DefaultCodeScanBudgetWallClockS,
		EnvAllowlist:        append([]string(nil), DefaultCodeScanEnvAllowlist...),
		Concurrency:         DefaultCodeScanConcurrency,
	}
}

var (
	envNameRE    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	envDenySub   = []string{"KEY", "TOKEN", "SECRET", "PASSWORD", "CREDENTIAL"}
	envDenyPref  = []string{"AWS_", "GOOGLE_", "AZURE_", "BELLU_", "BELLUCODE_"}
	envDenyExact = []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY"}
)

// ValidateEnvAllowlistName reports why name may not be passed to Foxguard, or
// nil when it is acceptable.
func ValidateEnvAllowlistName(name string) error {
	if !envNameRE.MatchString(name) {
		return fmt.Errorf("%q is not a valid variable name", name)
	}
	u := strings.ToUpper(name)
	for _, s := range envDenySub {
		if strings.Contains(u, s) {
			return fmt.Errorf("%q matches the credential pattern %s", name, s)
		}
	}
	for _, p := range envDenyPref {
		if strings.HasPrefix(u, p) {
			return fmt.Errorf("%q matches the cloud or Bellud prefix %s", name, p)
		}
	}
	for _, e := range envDenyExact {
		if u == e {
			return fmt.Errorf("%q is a proxy setting", name)
		}
	}
	return nil
}

// LoadCodeScan reads the code_scan.* keys through env. An empty value counts as
// unset. An invalid value for a key is reported once through warn (key and
// allowed range) and replaced by that key's default. A concurrency value below
// 1 or non-integer returns an error so startup fails. warn may be nil.
func LoadCodeScan(env func(string) (string, bool), warn func(msg string)) (CodeScan, error) {
	c := DefaultCodeScan()
	if warn == nil {
		warn = func(string) {}
	}
	get := func(key string) (string, bool) {
		v, _ := env(envName(key))
		v = strings.TrimSpace(v)
		return v, v != ""
	}
	bad := func(key, rng, v string) {
		warn(fmt.Sprintf("invalid %s %q: want %s; using the default", key, v, rng))
	}
	intKey := func(key string, lo, hi int64, set func(int64)) {
		v, ok := get(key)
		if !ok {
			return
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < lo || n > hi {
			bad(key, fmt.Sprintf("an integer from %d to %d", lo, hi), v)
			return
		}
		set(n)
	}

	pathKey := "code_scan.foxguard_path"
	pv, ok := get(pathKey)
	if !ok {
		if b := strings.TrimSpace(os.Getenv("BELLU_FOXGUARD_PATH")); b != "" {
			pv, ok = b, true
		}
	}
	if ok {
		if fi, err := os.Stat(pv); err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o111 == 0 {
			bad(pathKey, "an existing executable regular file or empty", pv)
		} else {
			c.FoxguardPath = pv
		}
	}

	intKey("code_scan.foxguard_timeout_s", 1, 3600, func(n int64) { c.FoxguardTimeoutS = int(n) })
	intKey("code_scan.max_sarif_bytes", 1<<20, 1<<30, func(n int64) { c.MaxSARIFBytes = n })
	intKey("code_scan.max_file_bytes", 1<<10, 100<<20, func(n int64) { c.MaxFileBytes = n })
	intKey("code_scan.max_findings", 1, 100000, func(n int64) { c.MaxFindings = int(n) })
	intKey("code_scan.max_files", 1, 10000000, func(n int64) { c.MaxFiles = int(n) })
	if v, ok := get("code_scan.verifier_enabled"); ok {
		b, err := strconv.ParseBool(v)
		if err != nil {
			bad("code_scan.verifier_enabled", "true or false", v)
		} else {
			c.VerifierEnabled = b
		}
	}
	intKey("code_scan.verifier_batch_size", 1, 100, func(n int64) { c.VerifierBatchSize = int(n) })
	intKey("code_scan.verifier_step_limit", 1, 100, func(n int64) { c.VerifierStepLimit = int(n) })
	intKey("code_scan.verifier_llm_timeout_s", 1, 3600, func(n int64) { c.VerifierLLMTimeoutS = int(n) })
	if v, ok := get("code_scan.budget_max_cost_usd"); ok {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 || f > 10000 {
			bad("code_scan.budget_max_cost_usd", "a decimal greater than 0 and at most 10000.00", v)
		} else {
			c.BudgetMaxCostUSD = f
		}
	}
	intKey("code_scan.budget_max_input_tokens", 1, 1000000000, func(n int64) { c.BudgetMaxInTokens = n })
	intKey("code_scan.budget_max_output_tokens", 1, 1000000000, func(n int64) { c.BudgetMaxOutTokens = n })
	intKey("code_scan.budget_max_findings_reviewed", 1, 100000, func(n int64) { c.BudgetMaxFindings = int(n) })
	intKey("code_scan.budget_max_wall_clock_s", 1, 86400, func(n int64) { c.BudgetMaxWallClockS = int(n) })

	if v, ok := get("code_scan.foxguard_env_allowlist"); ok {
		var names []string
		var reason error
		for _, p := range strings.Split(v, ",") {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			if err := ValidateEnvAllowlistName(p); err != nil {
				reason = err
				break
			}
			names = append(names, p)
		}
		if reason != nil {
			bad("code_scan.foxguard_env_allowlist",
				"comma-separated variable names that are not credential, proxy or Bellud names ("+reason.Error()+")", v)
		} else {
			c.EnvAllowlist = names
		}
	}

	if v, ok := get("code_scan.concurrency"); ok {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return c, fmt.Errorf("invalid code_scan.concurrency %q: want an integer of at least 1", v)
		}
		c.Concurrency = n
	}
	return c, nil
}
