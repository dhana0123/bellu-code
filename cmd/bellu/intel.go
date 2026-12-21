package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"time"

	"github.com/dhana0123/bellu-code/internal/auth"
	"github.com/dhana0123/bellu-code/internal/intellogin"
)

const intelUsage = "usage: bellu intel login|status|logout [--server URL]"

// intelSleep waits between device polls and stops early when ctx ends. Tests
// replace it.
var intelSleep = func(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// intelContext ends on Ctrl-C. Tests replace it.
var intelContext = func() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt)
}

// intelCommand runs `bellu intel login|status|logout` (Requirement 15). It is
// an HTTP client of the running server, found like `bellu code-graph build`
// (listen address from the configuration, Basic credential from BELLU_PASSWORD
// through the same listen config), so the server's in-memory key stays in sync.
// It never reads the Vault and never prints a key, token or device code.
func intelCommand(args []string, env cliEnv) error {
	if len(args) == 0 {
		return usagef("%s", intelUsage)
	}
	sub := args[0]
	if sub != "login" && sub != "status" && sub != "logout" {
		return usagef("unknown intel command %q\n%s", sub, intelUsage)
	}
	fs := flag.NewFlagSet("intel "+sub, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	server := fs.String("server", "", "URL of the running server")
	if err := fs.Parse(args[1:]); err != nil {
		return usagef("%v", err)
	}
	if fs.NArg() > 0 {
		return usagef("unexpected argument %q", fs.Arg(0))
	}
	base, password, err := serverProbe(env, *server)
	if err != nil {
		return err
	}
	if base == "" {
		return errIntelNoServer
	}
	c := &intelClient{base: base, password: password, http: &http.Client{Timeout: 30 * time.Second}}
	ctx, stop := intelContext()
	defer stop()
	switch sub {
	case "login":
		return c.login(ctx, env)
	case "status":
		return c.status(ctx, env)
	}
	return c.logout(ctx, env)
}

var errIntelNoServer = errors.New("no Bellu server is reachable; start one with `bellu serve` (or pass --server URL)")

type intelClient struct {
	base, password string
	http           *http.Client
}

// call performs one request and decodes a 2xx JSON answer into out. Error
// text carries the server's message only.
func (c *intelClient) call(ctx context.Context, method, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(nil))
	if err != nil {
		return err
	}
	if method != http.MethodGet && method != http.MethodDelete {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.password != "" {
		req.SetBasicAuth(auth.Username, c.password)
	}
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w (%s)", errIntelNoServer, c.base)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("server answered %d: %s", res.StatusCode, apiMessage(data))
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("bad server answer: %w", err)
	}
	return nil
}

func (c *intelClient) login(ctx context.Context, env cliEnv) error {
	var st intellogin.DeviceStart
	if err := c.call(ctx, http.MethodPost, "/api/intel/device/start", &st); err != nil {
		return cancelled(err)
	}
	fmt.Fprintf(env.stdout, "Open %s and enter the code: %s\n", st.VerificationURI, st.UserCode)
	if st.VerificationURIComplete != "" {
		fmt.Fprintf(env.stdout, "Or open this link directly: %s\n", st.VerificationURIComplete)
	}
	fmt.Fprintln(env.stdout, "Waiting for approval (Ctrl-C to cancel)...")
	interval := time.Duration(st.Interval) * time.Second
	if interval <= 0 {
		interval = 5 * time.Second
	}
	for {
		if err := intelSleep(ctx, interval); err != nil {
			return cancelled(err)
		}
		var p intellogin.DevicePoll
		if err := c.call(ctx, http.MethodPost, "/api/intel/device/poll", &p); err != nil {
			return cancelled(err)
		}
		switch p.Result {
		case "pending":
		case "connected":
			var s intellogin.Status
			if err := c.call(ctx, http.MethodGet, "/api/intel/status", &s); err != nil {
				return cancelled(err)
			}
			fmt.Fprintf(env.stdout, "Connected to Bellu Intel as %s\n", s.Email)
			return nil
		case "denied":
			return errors.New("sign-in denied: the request was declined in the browser")
		case "expired":
			return errors.New("sign-in expired: the code timed out; run `bellu intel login` again")
		default:
			return fmt.Errorf("unexpected poll result %q", p.Result)
		}
	}
}

func (c *intelClient) status(ctx context.Context, env cliEnv) error {
	var s intellogin.Status
	if err := c.call(ctx, http.MethodGet, "/api/intel/status", &s); err != nil {
		return cancelled(err)
	}
	state := s.State
	if state == "" {
		state = "disconnected"
	}
	fmt.Fprintf(env.stdout, "State: %s\n", state)
	if s.Email != "" {
		fmt.Fprintf(env.stdout, "Email: %s\n", s.Email)
	}
	if s.KeyLast4 != "" {
		fmt.Fprintf(env.stdout, "Key: ...%s\n", s.KeyLast4)
	}
	return nil
}

func (c *intelClient) logout(ctx context.Context, env cliEnv) error {
	var d struct {
		UpstreamRevoked bool `json:"upstreamRevoked"`
	}
	if err := c.call(ctx, http.MethodDelete, "/api/intel/connection", &d); err != nil {
		return cancelled(err)
	}
	if d.UpstreamRevoked {
		fmt.Fprintln(env.stdout, "Disconnected. The key was revoked at Bellu Intel.")
	} else {
		fmt.Fprintln(env.stdout, "Disconnected. The key could not be revoked at Bellu Intel; it was removed from this server only.")
	}
	return nil
}

// cancelled words a Ctrl-C.
func cancelled(err error) error {
	if errors.Is(err, context.Canceled) {
		return errors.New("cancelled")
	}
	return err
}
