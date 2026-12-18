package provider

// Configured is implemented by providers that need a setting besides their
// credential, for example an endpoint without a default. Configured reports
// whether that setting is present now; a provider that is not configured is
// not usable even with a credential.
type Configured interface {
	Configured() bool
}
