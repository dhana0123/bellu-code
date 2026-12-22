package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/selfupdate"
)

// updateCommand runs `bellu update check|install`.
func updateCommand(args []string, env cliEnv) error {
	if len(args) == 0 || (args[0] != "check" && args[0] != "install") {
		return usagef("usage: bellu update check|install")
	}
	if len(args) > 1 {
		return usagef("unexpected argument %q", args[1])
	}
	res, err := config.Load(config.Options{Getenv: env.getenv})
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	endpoint, st := res.Endpoint(config.EndpointUpdate)
	if st == config.StatusInvalid {
		endpoint = "invalid" // makes Check report an invalid endpoint
	}
	opts := selfupdate.CheckOptions{Endpoint: endpoint, Installed: version}
	if args[0] == "check" {
		var errBuf strings.Builder
		if selfupdate.RunCheck(ctx, env.stdout, &errBuf, opts) != 0 {
			return errors.New(strings.TrimSpace(errBuf.String()))
		}
		return nil
	}
	check, err := selfupdate.Check(ctx, opts)
	if err != nil {
		return err
	}
	fmt.Fprintln(env.stdout, check.Message())
	if !check.Configured || !check.Available {
		return nil
	}

	release, rst := res.Endpoint(config.EndpointRelease)
	if rst != config.StatusOK {
		return errors.New("cannot install: endpoints.release is not set to an http or https URL")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	if bundledWithDesktop(filepath.Dir(exe)) {
		return errors.New("this bellu ships inside the Bellu Code desktop app, which updates it; restart the app to get " + check.Latest)
	}
	if err := selfupdate.Install(ctx, selfupdate.InstallOptions{
		Release: release,
		Version: check.Latest,
		Dir:     filepath.Dir(exe),
	}); err != nil {
		return err
	}
	fmt.Fprintf(env.stdout, "updated to %s\n", check.Latest)
	return nil
}

// bundledWithDesktop reports whether dir is the desktop app's resources/bin folder (the app's
// app.asar sits one level up). Replacing that binary would leave it out of step with the app.
func bundledWithDesktop(dir string) bool {
	if filepath.Base(dir) != "bin" {
		return false
	}
	_, err := os.Stat(filepath.Join(filepath.Dir(dir), "app.asar"))
	return err == nil
}

// cleanupOldBinary deletes the bellu.old a previous update left behind.
func cleanupOldBinary() {
	if exe, err := os.Executable(); err == nil {
		selfupdate.CleanupOld(filepath.Dir(exe))
	}
}
