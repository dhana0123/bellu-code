package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	serverUser     = "bellucode"
	serverPassword = "parity-password"
)

// Server is a running `bellu serve` for the browser checks.
type Server struct {
	URL    string
	cmd    *exec.Cmd
	logs   *bytes.Buffer
	home   string
	exited chan error
}

// Logs returns what the server wrote so far.
func (s *Server) Logs() string { return s.logs.String() }

// serverEnv builds the server environment: the inherited one without any
// BELLU_* variable and without proxy settings, so no network endpoint is
// configured (Requirement 20.3), then the isolated home, the password, the
// scripted `fake` provider and the seed data.
func serverEnv(inherited []string, home, root, webDist string) []string {
	var env []string
	for _, kv := range inherited {
		k := strings.ToUpper(kv[:max(0, strings.IndexByte(kv, '='))])
		if strings.HasPrefix(k, "BELLU_") ||
			k == "HTTP_PROXY" || k == "HTTPS_PROXY" || k == "ALL_PROXY" || k == "HOME" || strings.HasPrefix(k, "XDG_") {
			continue
		}
		env = append(env, kv)
	}
	fixtures := filepath.Join(root, "testdata", "fixtures")
	return append(env,
		"HOME="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
		"XDG_DATA_HOME="+filepath.Join(home, ".local", "share"),
		"XDG_STATE_HOME="+filepath.Join(home, ".local", "state"),
		"XDG_CACHE_HOME="+filepath.Join(home, ".cache"),
		"BELLU_DISABLE_MODELS_FETCH=1",
		"BELLU_PASSWORD="+serverPassword,
		"BELLU_WEB_DIST="+webDist,
		"BELLU_PARITY_PROVIDER=fake",
		"BELLU_PARITY_PROVIDER_SCRIPT="+filepath.Join(fixtures, "provider", "one-tool-call.json"),
		"BELLU_PARITY_SEED_DIR="+filepath.Join(fixtures, "seed"),
	)
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// buildBelluScan builds the bellu-scan binary and copies it to dst, next to the
// server binary, where the server looks for it first. Without it the Scanners
// screen would show the scanner as unavailable.
func buildBelluScan(run Runner, root, dst string) error {
	dir := filepath.Join(root, "bellu-scan")
	if r := run(cmdSpec{Dir: dir, Name: "cargo", Args: []string{"build", "--release", "-p", "bellu-scan-cli", "--bin", "bellu-scan"}, Timeout: 40 * time.Minute}); r.Err != nil {
		return fmt.Errorf("build bellu-scan: %v\n%s", r.Err, tail(r.Output, maxOutput))
	}
	src := filepath.Join(dir, "target", "release", "bellu-scan")
	if d := os.Getenv("CARGO_TARGET_DIR"); d != "" {
		src = filepath.Join(d, "release", "bellu-scan")
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("build bellu-scan: %w", err)
	}
	if err := os.WriteFile(dst, data, 0o755); err != nil {
		return err
	}
	return os.Chmod(dst, 0o755)
}

// StartServer builds the server binary, starts it on a free loopback port and
// waits until GET /api/info answers 200.
func StartServer(run Runner, root, workDir, webDist string, wait time.Duration) (*Server, error) {
	bin := filepath.Join(workDir, "bellu")
	if r := run(cmdSpec{Dir: root, Name: "go", Args: []string{"build", "-o", bin, "./cmd/bellu"}, Timeout: 20 * time.Minute}); r.Err != nil {
		return nil, fmt.Errorf("build the server: %v\n%s", r.Err, tail(r.Output, maxOutput))
	}
	if err := buildBelluScan(run, root, filepath.Join(workDir, "bellu-scan")); err != nil {
		return nil, err
	}
	home := filepath.Join(workDir, "home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, err
	}
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	logs := &bytes.Buffer{}
	cmd := exec.Command(bin, "serve", "--hostname", "127.0.0.1", "--port", strconv.Itoa(port))
	cmd.Dir = filepath.Join(root, "testdata", "fixtures") // the seed paths are relative to it
	cmd.Env = serverEnv(os.Environ(), home, root, webDist)
	cmd.Stdout, cmd.Stderr = logs, logs
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	s := &Server{URL: "http://127.0.0.1:" + strconv.Itoa(port), cmd: cmd, logs: logs, home: home, exited: make(chan error, 1)}
	exited := s.exited
	go func() { exited <- cmd.Wait() }()
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		select {
		case err := <-exited:
			return nil, fmt.Errorf("the server exited before it was ready: %v\n%s", err, tail(logs.String(), maxOutput))
		default:
		}
		req, _ := http.NewRequest("GET", s.URL+"/api/info", nil)
		req.SetBasicAuth(serverUser, serverPassword)
		if resp, err := (&http.Client{Timeout: 2 * time.Second}).Do(req); err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode == 200 {
				return s, nil
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	return nil, fmt.Errorf("the server was not ready within %s\n%s", wait, tail(logs.String(), maxOutput))
}

// Stop ends the server with SIGTERM, then kills it after 10 s.
func (s *Server) Stop() {
	if s == nil || s.cmd.Process == nil {
		return
	}
	_ = s.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-s.exited:
	case <-time.After(10 * time.Second):
		_ = s.cmd.Process.Kill()
		<-s.exited
	}
}

// pwReport is the part of the Playwright JSON reporter output the runner reads.
type pwReport struct {
	Suites []pwSuite `json:"suites"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

type pwSuite struct {
	Title  string    `json:"title"`
	Suites []pwSuite `json:"suites"`
	Specs  []struct {
		Title string `json:"title"`
		File  string `json:"file"`
		Tests []struct {
			Results []struct {
				Status   string `json:"status"`
				Duration int64  `json:"duration"`
				Error    struct {
					Message string `json:"message"`
				} `json:"error"`
				Attachments []struct {
					Name        string `json:"name"`
					Path        string `json:"path"`
					ContentType string `json:"contentType"`
				} `json:"attachments"`
			} `json:"results"`
		} `json:"tests"`
	} `json:"specs"`
}

// screenOf finds the Main_Screen a spec belongs to from its title or file name.
func screenOf(title, file string) string {
	hay := strings.ToLower(title + " " + filepath.Base(file))
	for _, s := range Screens {
		if strings.Contains(hay, strings.ToLower(s)) {
			return s
		}
	}
	return ""
}

// ParsePlaywright maps a Playwright JSON report to one check per Main_Screen.
// A screen passes only when every spec of it passed; a screen with no spec is
// reported as not run. The first failing result decides the step and output.
func ParsePlaywright(data []byte) ([]Check, error) {
	var rep pwReport
	if err := json.Unmarshal(data, &rep); err != nil {
		return nil, fmt.Errorf("playwright report: %w", err)
	}
	byScreen := map[string]*Check{}
	var walk func(s pwSuite)
	walk = func(s pwSuite) {
		for _, sp := range s.Specs {
			scr := screenOf(sp.Title, sp.File)
			if scr == "" {
				continue
			}
			c := byScreen[scr]
			if c == nil {
				c = &Check{Group: GroupBrowser, Screen: scr, Step: sp.Title, Status: StatusPassed}
				byScreen[scr] = c
			}
			for _, t := range sp.Tests {
				if len(t.Results) == 0 {
					continue
				}
				res := t.Results[len(t.Results)-1]
				c.DurationMs += res.Duration
				if res.Status == "passed" {
					continue
				}
				if c.Status == StatusFailed {
					continue // keep the first failure
				}
				c.Status, c.Step, c.Output = StatusFailed, sp.Title, tail(res.Error.Message, maxOutput)
				if res.Status == "timedOut" {
					c.Cause = "timeout"
				}
				for _, a := range res.Attachments {
					if strings.HasPrefix(a.ContentType, "image/") && a.Path != "" {
						c.Screenshot = a.Path
					}
				}
			}
		}
		for _, sub := range s.Suites {
			walk(sub)
		}
	}
	for _, s := range rep.Suites {
		walk(s)
	}
	var out []Check
	for _, scr := range Screens {
		if c := byScreen[scr]; c != nil {
			out = append(out, *c)
			continue
		}
		msg := "no browser check ran for this screen"
		if len(rep.Errors) > 0 {
			msg += ": " + rep.Errors[0].Message
		}
		out = append(out, Check{Group: GroupBrowser, Screen: scr, Step: "browser check", Status: StatusFailed, Cause: "not-run", Output: tail(msg, maxOutput)})
	}
	return out, nil
}

// allBrowserFailed marks every Main_Screen as failed with the same reason.
func allBrowserFailed(step, cause, output string) []Check {
	var out []Check
	for _, scr := range Screens {
		out = append(out, Check{Group: GroupBrowser, Screen: scr, Step: step, Status: StatusFailed, Cause: cause, Output: tail(output, maxOutput)})
	}
	return out
}

// RunBrowserChecks runs the Playwright suite of the app against the server. A
// missing server, app build or suite fails every screen; the run continues.
func RunBrowserChecks(run Runner, root, workDir, shots string, srv *Server, startErr error) []Check {
	if startErr != nil {
		return allBrowserFailed("start the server", "not-run", startErr.Error())
	}
	appDir := filepath.Join(root, "web", "packages", "app")
	if _, err := os.Stat(filepath.Join(appDir, "playwright.config.ts")); err != nil {
		return allBrowserFailed("find the browser suite", "not-run", "web/packages/app/playwright.config.ts does not exist")
	}
	_ = os.MkdirAll(shots, 0o755)
	jsonOut := filepath.Join(workDir, "playwright.json")
	r := run(cmdSpec{Dir: appDir, Name: "pnpm", Args: []string{"exec", "playwright", "test", "--reporter=json"},
		Env: []string{
			"PLAYWRIGHT_JSON_OUTPUT_NAME=" + jsonOut,
			"BELLU_PARITY_URL=" + srv.URL,
			"BELLU_PARITY_USER=" + serverUser,
			"BELLU_PARITY_PASSWORD=" + serverPassword,
			"BELLU_PARITY_SCREENSHOTS=" + shots,
		}, Timeout: 30 * time.Minute})
	data, err := os.ReadFile(jsonOut)
	if err != nil {
		return allBrowserFailed("playwright test", "not-run", "no report was written: "+r.Output)
	}
	checks, perr := ParsePlaywright(data)
	if perr != nil {
		return allBrowserFailed("playwright test", "not-run", perr.Error()+"\n"+r.Output)
	}
	return checks
}
