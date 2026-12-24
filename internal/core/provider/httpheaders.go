package provider

import "net/http"

// Version is the Bellu build version used in the User-Agent header. The
// command sets it at startup.
var Version = "dev"

// UserAgent returns the Bellu User-Agent value.
func UserAgent() string { return "bellu/" + Version }

// userAgentProviders are the providers where OpenCode sends a User-Agent on
// model requests. Copilot sets its own and is not listed.
var userAgentProviders = map[string]bool{"openrouter": true, "azure": true}

// DefaultHeaders returns the headers Bellu sends by default for a provider.
func DefaultHeaders(providerID string) http.Header {
	h := http.Header{}
	if userAgentProviders[providerID] {
		h.Set("User-Agent", UserAgent())
	}
	if providerID == "openrouter" {
		h.Set("HTTP-Referer", "https://bellu.dev/")
		h.Set("X-Title", "Bellu Code")
	}
	return h
}

// MergeHeaders returns the default headers for a provider with configured
// headers applied over them: a configured value wins.
func MergeHeaders(providerID string, configured map[string]string) map[string]string {
	out := map[string]string{}
	for k, vs := range DefaultHeaders(providerID) {
		out[k] = vs[0]
	}
	for k, v := range configured {
		// Header names are case-insensitive; drop a default the config overrides.
		ck := http.CanonicalHeaderKey(k)
		for dk := range out {
			if http.CanonicalHeaderKey(dk) == ck {
				delete(out, dk)
			}
		}
		out[k] = v
	}
	return out
}
