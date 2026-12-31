package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/auth"
	"github.com/dhana0123/bellu-code/internal/codegraph"
	"github.com/dhana0123/bellu-code/internal/codelink"
	"github.com/dhana0123/bellu-code/internal/config"
	coreconfig "github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/httpapi"
	"github.com/dhana0123/bellu-code/internal/graph"
)

// serverProbe returns the base URL and password of a Bellu server that
// accepts connections for this user's data folder, or "" when none runs.
// Tests replace it.
var serverProbe = defaultServerProbe

// localBuild builds in this process over a Bellu_Graph opened from the data
// folder. Tests replace it.
var localBuild = defaultLocalBuild

// defaultServerProbe dials the configured listen address (or --server).
func defaultServerProbe(env cliEnv, server string) (base, password string, err error) {
	projectDir, err := os.Getwd()
	if err != nil {
		return "", "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", err
	}
	snap, err := coreconfig.Startup(coreconfig.Options{Project: projectDir, Home: home}, io.Discard)
	if err != nil {
		return "", "", errors.New("invalid configuration")
	}
	cfg := listenConfig(snap.Current().Config, "")
	if server != "" {
		return strings.TrimRight(server, "/"), cfg.Password, nil
	}
	addr := net.JoinHostPort(dialHost(cfg.Hostname), strconv.Itoa(cfg.Port))
	if !belluAnswers("http://" + addr) {
		// Nothing answers there as a Bellu server: no base. The password is
		// still returned for callers that start their own server.
		return "", cfg.Password, nil
	}
	return "http://" + addr, cfg.Password, nil
}

// probeTimeout bounds the check that a Bellu server answers on the listen
// address.
const probeTimeout = 2 * time.Second

// belluAnswers reports whether a Bellu server answers GET /api/info at base. An
// open port is not enough: an SSH tunnel whose far end is down, or another
// program, accepts the connection and never answers, and the caller would wait
// on it instead of starting its own server. A 401 is a Bellu server that wants
// the password, so it counts.
func belluAnswers(base string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/info", nil)
	if err != nil {
		return false
	}
	res, err := (&http.Client{Timeout: probeTimeout}).Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		return true
	}
	if res.StatusCode != http.StatusOK {
		return false
	}
	var info struct {
		Version string `json:"version"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&info) != nil {
		return false
	}
	return true
}

func defaultLocalBuild(ctx context.Context, root string) (codegraph.BuildReport, error) {
	gcfg, err := graph.LoadConfig()
	if err != nil {
		return codegraph.BuildReport{}, fmt.Errorf("graph config: %w", err)
	}
	eng, err := graph.Open(ctx, gcfg)
	if err != nil {
		return codegraph.BuildReport{}, fmt.Errorf("graph unavailable: %w", err)
	}
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), childStopTimeout)
		defer cancel()
		_ = eng.Close(c)
	}()
	if st := graph.StateOf(eng); st.Kind != graph.StateReady {
		return codegraph.BuildReport{}, fmt.Errorf("graph is not ready (state %s)", st.Kind)
	}
	dd, _ := config.DataDir()
	rep, err := codegraph.Build(ctx, eng, codegraph.BuildRequest{Root: root, DataDir: dd})
	if err == nil {
		// Refresh the links to findings; the findings store belongs to the server.
		if _, lerr := codelink.Link(ctx, eng, nil, codelink.Request{Root: root}); lerr != nil && ctx.Err() == nil {
			fmt.Fprintln(os.Stderr, "warning: code links:", lerr)
		}
	}
	return rep, err
}

// buildViaServer posts the build to a running server.
func buildViaServer(ctx context.Context, base, password, root string) (codegraph.BuildReport, error) {
	body, _ := json.Marshal(httpapi.CodeBuildRequest{Path: root})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+httpapi.CodeBuildPath, bytes.NewReader(body))
	if err != nil {
		return codegraph.BuildReport{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if password != "" {
		req.SetBasicAuth(auth.Username, password)
	}
	res, err := (&http.Client{Timeout: 30 * time.Minute}).Do(req)
	if err != nil {
		return codegraph.BuildReport{}, fmt.Errorf("cannot reach the server at %s: %w", base, err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return codegraph.BuildReport{}, err
	}
	if res.StatusCode != http.StatusOK {
		return codegraph.BuildReport{}, fmt.Errorf("server answered %d: %s", res.StatusCode, apiMessage(data))
	}
	var rep codegraph.BuildReport
	if err := json.Unmarshal(data, &rep); err != nil {
		return codegraph.BuildReport{}, fmt.Errorf("bad server answer: %w", err)
	}
	return rep, nil
}

// codeGraphCommand runs `bellu code-graph build [--server URL] [--local] REPO`
// (Requirements 14.1, 17.5). With a server running for this data folder the
// build goes through POST /api/experimental/graph/code/build; otherwise it
// runs in this process. Exit 0 for success or success_with_warnings, 1 for
// failed.
func codeGraphCommand(args []string, env cliEnv) error {
	const usage = "usage: bellu code-graph build [--server URL] [--local] REPO"
	if len(args) == 0 || args[0] != "build" {
		return usagef("%s", usage)
	}
	fs := flag.NewFlagSet("code-graph build", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	server := fs.String("server", "", "URL of a running server to build through")
	local := fs.Bool("local", false, "build in this process even when a server runs")
	if err := fs.Parse(args[1:]); err != nil {
		return usagef("%v", err)
	}
	if fs.NArg() != 1 {
		return usagef("%s", usage)
	}
	if *local && *server != "" {
		return usagef("--local and --server cannot be combined")
	}
	root, err := filepath.Abs(fs.Arg(0))
	if err != nil {
		return err
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return fmt.Errorf("%s is not a directory", fs.Arg(0))
	}

	ctx := context.Background()
	var (
		rep  codegraph.BuildReport
		berr error
	)
	base := ""
	password := ""
	if !*local {
		if base, password, err = serverProbe(env, *server); err != nil {
			return err
		}
	}
	if base != "" {
		rep, berr = buildViaServer(ctx, base, password, root)
		if berr != nil && rep.Status == "" {
			return berr
		}
	} else {
		rep, berr = localBuild(ctx, root)
	}
	printBuildReport(env.stdout, rep)
	if rep.Status == codegraph.StatusFailed || (rep.Status == "" && berr != nil) {
		cause := rep.Cause
		if cause == "" && berr != nil {
			cause = berr.Error()
		}
		if cause == "" {
			cause = "build failed"
		}
		return errors.New(cause)
	}
	return nil
}

func printBuildReport(w io.Writer, r codegraph.BuildReport) {
	fmt.Fprintf(w, "repo %s\n", r.RepoID)
	fmt.Fprintf(w, "written %d entities, %d relations; retired %d\n", r.Entities, r.Relations, r.Retired)
	if n := len(r.Skipped); n > 0 {
		fmt.Fprintf(w, "skipped %d files\n", n)
	}
	fmt.Fprintf(w, "status %s\n", r.Status)
}
