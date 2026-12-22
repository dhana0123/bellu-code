// Package selfupdate checks for, downloads and installs Bellu releases.
package selfupdate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"golang.org/x/mod/semver"

	"github.com/dhana0123/bellu-code/internal/core/config"
)

// CheckTimeout is how long the update endpoint has to respond.
const CheckTimeout = 10 * time.Second

// NotConfiguredMessage is printed when endpoints.update is unset.
const NotConfiguredMessage = "updates are not configured (endpoints.update)"

const maxBody = 1 << 20

// Reason classifies a failed check.
type Reason string

const (
	ReasonTimeout     Reason = "timeout"
	ReasonUnreachable Reason = "unreachable"
	ReasonInvalid     Reason = "invalid response"
)

// CheckError is returned when the update check fails (exit code 1).
type CheckError struct {
	Reason Reason
	Detail string
}

func (e *CheckError) Error() string {
	if e.Detail == "" {
		return fmt.Sprintf("update check failed: %s", e.Reason)
	}
	return fmt.Sprintf("update check failed: %s: %s", e.Reason, e.Detail)
}

// CheckOptions configures Check.
type CheckOptions struct {
	// Endpoint is the resolved endpoints.update URL; empty means unset.
	Endpoint string
	// Installed is the running version, with or without a leading "v".
	Installed string
	// Client performs the request; nil uses a client with CheckTimeout.
	Client *http.Client
	// Timeout overrides CheckTimeout when positive.
	Timeout time.Duration
}

// CheckResult is the outcome of a successful check.
type CheckResult struct {
	// Configured is false when no request was made.
	Configured bool
	Installed  string
	Latest     string
	// Available is true when Latest is higher than Installed.
	Available bool
}

// Message is the line shown to the user.
func (r CheckResult) Message() string {
	switch {
	case !r.Configured:
		return NotConfiguredMessage
	case r.Available:
		return fmt.Sprintf("update available: installed %s, latest %s", r.Installed, r.Latest)
	default:
		return fmt.Sprintf("up to date (%s)", r.Installed)
	}
}

// Canonical returns v as a semver string with a leading "v" and reports
// whether it is valid.
func Canonical(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", false
	}
	if !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	if !semver.IsValid(v) {
		return "", false
	}
	return v, true
}

// Newer reports whether latest is strictly higher than installed by semantic
// version ordering. Invalid versions are never newer.
func Newer(latest, installed string) bool {
	l, ok := Canonical(latest)
	if !ok {
		return false
	}
	i, ok := Canonical(installed)
	if !ok {
		return false
	}
	return semver.Compare(l, i) > 0
}

// Check queries the update endpoint and compares versions. With an empty
// endpoint it sends no request and returns Configured=false and a nil error.
func Check(ctx context.Context, o CheckOptions) (CheckResult, error) {
	res := CheckResult{Installed: strings.TrimPrefix(strings.TrimSpace(o.Installed), "v")}
	if strings.TrimSpace(o.Endpoint) == "" {
		return res, nil
	}
	res.Configured = true
	if !config.ValidEndpointURL(o.Endpoint) {
		return res, &CheckError{Reason: ReasonInvalid, Detail: "endpoints.update is not an absolute http or https URL"}
	}
	if _, ok := Canonical(o.Installed); !ok {
		return res, &CheckError{Reason: ReasonInvalid, Detail: fmt.Sprintf("installed version %q is not a semantic version", o.Installed)}
	}
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = CheckTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	client := o.Client
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(o.Endpoint), nil)
	if err != nil {
		return res, &CheckError{Reason: ReasonInvalid, Detail: err.Error()}
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return res, classify(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return res, &CheckError{Reason: ReasonInvalid, Detail: "no published release found (HTTP 404)"}
	}
	if resp.StatusCode != http.StatusOK {
		return res, &CheckError{Reason: ReasonInvalid, Detail: fmt.Sprintf("HTTP %d", resp.StatusCode)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return res, classify(err)
	}
	// Either {"version": "x.y.z"} or a GitHub release object, whose tag is "vX.Y.Z".
	var payload struct {
		Version string `json:"version"`
		TagName string `json:"tag_name"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return res, &CheckError{Reason: ReasonInvalid, Detail: "response is not JSON with a version"}
	}
	if payload.Version == "" {
		payload.Version = payload.TagName
	}
	latest, ok := Canonical(payload.Version)
	if !ok {
		return res, &CheckError{Reason: ReasonInvalid, Detail: fmt.Sprintf("version %q is not a semantic version", payload.Version)}
	}
	res.Latest = strings.TrimPrefix(latest, "v")
	res.Available = Newer(latest, o.Installed)
	return res, nil
}

func classify(err error) error {
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
		return &CheckError{Reason: ReasonTimeout, Detail: "no response within the time limit"}
	}
	return &CheckError{Reason: ReasonUnreachable, Detail: err.Error()}
}

// RunCheck performs Check, writes the outcome to out (success) or errOut
// (failure) and returns the process exit code: 0 for up to date, available or
// not configured; 1 for a failed check.
func RunCheck(ctx context.Context, out, errOut io.Writer, o CheckOptions) int {
	res, err := Check(ctx, o)
	if err != nil {
		fmt.Fprintln(errOut, err.Error())
		return 1
	}
	fmt.Fprintln(out, res.Message())
	return 0
}
