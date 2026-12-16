package bskg

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

// RegisterPath is the public BSKG endpoint that issues a per-install key.
const RegisterPath = "/v1/keys/register"

// Register asks BSKG for a new per-install API key. It sends no body and no
// identifying data. The URL must pass the same https/loopback rule as the
// client. Failures map to gap causes and never include the key.
func Register(ctx context.Context, rawURL string, timeout time.Duration, hc *http.Client) (string, error) {
	base := usableURL(rawURL)
	if base == nil {
		return "", &GapError{Cause: CauseNotConfigured}
	}
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	cl := &http.Client{}
	if hc != nil {
		cp := *hc
		cl = &cp
	}
	cl.Timeout = timeout
	cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	u := *base
	u.Path = strings.TrimRight(u.Path, "/") + RegisterPath
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), nil)
	if err != nil {
		return "", &GapError{Cause: CauseNotConfigured}
	}
	resp, err := cl.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "", &GapError{Cause: CauseTimeout}
		}
		return "", &GapError{Cause: CauseUnreachable}
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return "", &GapError{Cause: CauseRateLimited}
	case resp.StatusCode != http.StatusCreated:
		return "", &GapError{Cause: CauseUnreachable}
	}
	var out struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&out); err != nil || strings.TrimSpace(out.Key) == "" {
		return "", &GapError{Cause: CauseUnreachable}
	}
	return strings.TrimSpace(out.Key), nil
}
