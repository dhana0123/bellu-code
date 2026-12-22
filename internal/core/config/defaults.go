package config

// Built-in defaults. Service endpoints have no default except the release
// location (design D15) and the update check, which both point at the public
// GitHub releases; the hosted Graph is reached through Intel. Keep
// these equal to the `default=` schema tags in config.go; schema_test.go checks it.
const (
	DefaultHostname           = "127.0.0.1"
	DefaultPort               = 4096
	DefaultReleaseURL         = "https://github.com/dhana0123/bellu-code/releases"
	DefaultUpdateURL          = "https://api.github.com/repos/dhana0123/bellu-code/releases/latest"
	DefaultIntelURL           = "https://intel.belluai.com"
	DefaultStreamIdleTimeoutS = 120
	DefaultMaxRetries         = 10
	DefaultSubagentDepth      = 1
	DefaultKeepTokens         = 15000
	DefaultMCPTimeoutS        = 30
	DefaultJobTimeout         = "1h"
	DefaultBSKGTTLHours       = 24
	DefaultBSKGBatchSize      = 100
	DefaultBSKGRequestsPerMin = 60
	DefaultBSKGBackoffInitial = "1m"
	DefaultBSKGBackoffMax     = "60m"
	DefaultToolOutputLines    = 2000
	DefaultToolOutputBytes    = 50 * 1024
)

// Default returns the lowest-precedence configuration layer. Each call returns
// a fresh value that the caller may modify.
func Default() Config {
	auto := true
	retries := DefaultMaxRetries
	depth := DefaultSubagentDepth
	keep := DefaultKeepTokens
	precompute := false
	return Config{
		Schema:     SchemaURL,
		Compaction: &Compaction{Auto: &auto, KeepTokens: &keep, Precompute: &precompute},
		Server:     &Server{Hostname: DefaultHostname, Port: DefaultPort},
		Endpoints:  &Endpoints{Release: DefaultReleaseURL, Update: DefaultUpdateURL},
		Runtime:    &Runtime{StreamIdleTimeoutS: DefaultStreamIdleTimeoutS, MaxRetries: &retries, SubagentDepth: &depth},
		Paths:      &Paths{},
		ToolOutput: &ToolOutput{MaxLines: DefaultToolOutputLines, MaxBytes: DefaultToolOutputBytes},
		Scanner:    &Scanner{JobTimeout: DefaultJobTimeout},
		Intel:      &Intel{URL: DefaultIntelURL},
		BSKG: &BSKG{
			TTLHours:          DefaultBSKGTTLHours,
			BatchSize:         DefaultBSKGBatchSize,
			RequestsPerMinute: DefaultBSKGRequestsPerMin,
			BackoffInitial:    DefaultBSKGBackoffInitial,
			BackoffMax:        DefaultBSKGBackoffMax,
		},
	}
}
