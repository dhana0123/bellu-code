package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	coreconfig "github.com/dhana0123/bellu-code/internal/core/config"
)

// openBrowser opens a URL in the system default browser. Tests replace it.
var openBrowser = defaultOpenBrowser

// browserCommand returns the program and arguments that open url on goos.
func browserCommand(goos, url string) (string, []string) {
	switch goos {
	case "darwin":
		return "open", []string{url}
	case "windows":
		return "rundll32", []string{"url.dll,FileProtocolHandler", url}
	default:
		return "xdg-open", []string{url}
	}
}

func defaultOpenBrowser(url string) error {
	prog, args := browserCommand(runtime.GOOS, url)
	if out, err := exec.Command(prog, args...).CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("%s: %w: %s", prog, err, msg)
		}
		return fmt.Errorf("%s: %w", prog, err)
	}
	return nil
}

// appURL is the Bellu_App URL for a listen host and port.
func appURL(host string, port int) string {
	return "http://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/"
}

// listenPort returns the port the listener is bound to, or fallback.
func listenPort(ln net.Listener, fallback int) int {
	if a, ok := ln.Addr().(*net.TCPAddr); ok {
		return a.Port
	}
	return fallback
}

// dialHost maps a wildcard listen address to one a client can dial.
func dialHost(host string) string {
	switch host {
	case "", "0.0.0.0":
		return "127.0.0.1"
	case "::":
		return "::1"
	}
	return host
}

// openCommand runs `bellu open`: it opens the Bellu_App URL of the configured
// server in the default browser (Requirement 17.4).
func openCommand(args []string, env cliEnv) error {
	fs := flag.NewFlagSet("open", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	hostname := fs.String("hostname", "", "server hostname")
	port := fs.Int("port", 0, "server port")
	if err := fs.Parse(args); err != nil {
		return usagef("%v", err)
	}
	if fs.NArg() > 0 {
		return usagef("unexpected argument %q", fs.Arg(0))
	}
	if *port < 0 || *port > 65535 {
		return usagef("invalid port %d", *port)
	}
	hostSet := false
	fs.Visit(func(f *flag.Flag) { hostSet = hostSet || f.Name == "hostname" })
	if hostSet && strings.TrimSpace(*hostname) == "" {
		return usagef("invalid empty hostname")
	}

	projectDir, err := os.Getwd()
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	snap, err := coreconfig.Startup(coreconfig.Options{Project: projectDir, Home: home}, env.stderr)
	if err != nil {
		return errors.New("invalid configuration")
	}
	cfg := listenConfig(snap.Current().Config, "")
	if hostSet {
		cfg.Hostname = *hostname
	}
	if *port > 0 {
		cfg.Port = *port
	}

	host := dialHost(cfg.Hostname)
	addr := net.JoinHostPort(host, strconv.Itoa(cfg.Port))
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		return fmt.Errorf("server is not reachable at %s: %w", addr, err)
	}
	_ = conn.Close()

	url := appURL(host, cfg.Port)
	if err := openBrowser(url); err != nil {
		return fmt.Errorf("cannot open the browser for %s: %w", url, err)
	}
	fmt.Fprintf(env.stdout, "Bellu Code: %s\n", url)
	return nil
}
