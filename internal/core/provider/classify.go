package provider

import (
	"net/http"
	"regexp"
	"strings"
)

// Ported from OpenCode ai/src/provider-error.ts (QUOTA_CODES, QUOTA_TEXT,
// RATE_LIMIT_TEXT and the order of checks in classifyProviderFailure).

var quotaCodes = map[string]bool{
	"insufficient_quota":     true,
	"usage_not_included":     true,
	"billing_error":          true,
	"gousagelimiterror":      true,
	"budgetlimiterror":       true,
	"freeusagelimiterror":    true,
	"freelimitgoactiveerror": true,
	"creditlimitexceeded":    true,
}

var (
	// Go has no lookbehind; the two guarded alternatives are checked by hand.
	quotaTextRe      = regexp.MustCompile(`(?i)insufficient[-_\s]?(?:quota|balance)|budget exceeded|usage limit|package has expired|plan does not yet include`)
	quotaExceededRe  = regexp.MustCompile(`(?i)quota[-_\s]?exceeded`)
	limitExhaustedRe = regexp.MustCompile(`(?i)limit exhausted`)
	rateSuffixRe     = regexp.MustCompile(`(?i)rate[-_\s]?$`)
	rateLimitTextRe  = regexp.MustCompile(`(?i)rate increased too quickly|rate[-_\s]?limit|too[_\s]?many[_\s]?requests`)
	codeFieldRe      = regexp.MustCompile(`(?i)"(?:code|type|status|reason|__type)"\s*:\s*"([A-Za-z0-9_.#-]+)"`)
	gatewayLabelRe   = regexp.MustCompile(`^[^:\n]+: \[([A-Za-z0-9_.-]+)\]`)
	leadingCodeRe    = regexp.MustCompile(`^([a-z][a-z0-9_]+): `)
)

func quotaText(text string) bool {
	if quotaTextRe.MatchString(text) {
		return true
	}
	lower := strings.ToLower(text)
	for _, m := range quotaExceededRe.FindAllStringIndex(lower, -1) {
		if !strings.HasSuffix(lower[:m[0]], "token_") {
			return true
		}
	}
	for _, m := range limitExhaustedRe.FindAllStringIndex(lower, -1) {
		if !rateSuffixRe.MatchString(lower[:m[0]]) {
			return true
		}
	}
	return false
}

func errorCodes(text string) []string {
	var out []string
	for _, m := range codeFieldRe.FindAllStringSubmatch(text, -1) {
		out = append(out, strings.ToLower(m[1]))
	}
	if m := gatewayLabelRe.FindStringSubmatch(text); m != nil {
		out = append(out, strings.ToLower(m[1]))
	}
	// Adapters prefix stream error text with "<code>: ".
	if m := leadingCodeRe.FindStringSubmatch(text); m != nil {
		out = append(out, m[1])
	}
	return out
}

// Classify reads the status and body (or message) of a failed response and
// returns KindQuota when the account is out of budget, KindRateLimit when it
// is throttled, and otherwise the kind of the status (KindServer for status
// 0). The same status and body always give the same kind.
func Classify(status int, body string) ErrKind {
	codes := errorCodes(body)
	isQuota := status == http.StatusPaymentRequired || (status == http.StatusTooManyRequests && quotaText(body))
	for _, c := range codes {
		if quotaCodes[c] {
			isQuota = true
		}
	}
	if isQuota {
		return KindQuota
	}
	if status != http.StatusUnauthorized && status != http.StatusForbidden {
		rate := status == http.StatusTooManyRequests || rateLimitTextRe.MatchString(body)
		for _, c := range codes {
			if strings.Contains(c, "rate_limit") || c == "too_many_requests" || c == "throttlingexception" {
				rate = true
			}
		}
		if rate && (status == 0 || status == http.StatusTooManyRequests || status < 500) {
			return KindRateLimit
		}
	}
	if status == 0 {
		return KindServer
	}
	return KindForStatus(status)
}
