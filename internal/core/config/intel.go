package config

import (
	"fmt"
	"net"
	"net/url"
)

// ValidateIntelURL requires https, except for a loopback host (the rule of the
// BSKG URL). The error names intel.url.
func ValidateIntelURL(raw string) error {
	u, err := url.Parse(raw)
	bad := fmt.Errorf("invalid intel.url %q: want an https URL (http only for a loopback host)", raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return bad
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		h := u.Hostname()
		if h == "localhost" {
			return nil
		}
		if ip := net.ParseIP(h); ip != nil && ip.IsLoopback() {
			return nil
		}
	}
	return bad
}
