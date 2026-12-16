package config

// Built-in defaults. Service endpoints have no default except the release
// location and the BSKG URL (design D15). Keep these equal to the `default=`
// schema tags in config.go; schema_test.go checks it.
const (
	DefaultHostname           = "127.0.0.1"
	DefaultPort               = 4096
	DefaultReleaseURL         = "https://github.com/dhana0123/bellu-code/releases"
	DefaultBSKGURL            = "https://graph.belluai.com"
	DefaultStreamIdleTimeoutS = 120
	DefaultMaxRetries         = 3
	DefaultReserveTokens      = 20000
	DefaultMCPTimeoutS        = 30
	DefaultJobTimeout         = "1h"
	DefaultBSKGTTLHours       = 24
	DefaultBSKGBatchSize      = 100
	DefaultBSKGRequestsPerMin = 60
	DefaultBSKGBackoffInitial = "1m"
	DefaultBSKGBackoffMax     = "60m"
)

// Default returns the lowest-precedence configuration layer. Each call returns
// a fresh value that the caller may modify.
func Default() Config {
	auto := true
	retries := DefaultMaxRetries
	reserve := DefaultReserveTokens
	return Config{
		Schema:     SchemaURL,
		Compaction: &Compaction{Auto: &auto, ReserveTokens: &reserve},
		Server:     &Server{Hostname: DefaultHostname, Port: DefaultPort},
		Endpoints:  &Endpoints{Release: DefaultReleaseURL},
		Runtime:    &Runtime{StreamIdleTimeoutS: DefaultStreamIdleTimeoutS, MaxRetries: &retries},
		Paths:      &Paths{},
		Scanner:    &Scanner{JobTimeout: DefaultJobTimeout},
		BSKG: &BSKG{
			URL:               DefaultBSKGURL,
			TTLHours:          DefaultBSKGTTLHours,
			BatchSize:         DefaultBSKGBatchSize,
			RequestsPerMinute: DefaultBSKGRequestsPerMin,
			BackoffInitial:    DefaultBSKGBackoffInitial,
			BackoffMax:        DefaultBSKGBackoffMax,
		},
	}
}
