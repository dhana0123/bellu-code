package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// installedVersionTimeout bounds the read of the installed version at exit.
const installedVersionTimeout = 3 * time.Second

// installedVersionReader reads the version of the binary on disk. The default
// runs `<executable> version`; tests pass a function.
type installedVersionReader func() (string, error)

// readInstalledVersion runs `bellu version` on the executable of this process.
// While the TUI ran, `bellu update` may have replaced that file; the Linux
// kernel then reports the old path with a " (deleted)" suffix, which is
// removed so the new file is found.
func readInstalledVersion() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	exe = strings.TrimSuffix(exe, " (deleted)")
	ctx, cancel := context.WithTimeout(context.Background(), installedVersionTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, "version").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// exitVersionLines returns the line printed after the resume line when
// `bellu update` installed a newer version while the TUI ran (Requirement
// 21.152). It returns nothing when stdout is not a terminal, when the
// installed version cannot be read or is not a version number (Requirement
// 21.153), or when it is not newer than own.
func exitVersionLines(stdoutTTY bool, own string, read installedVersionReader) []string {
	if !stdoutTTY || read == nil {
		return nil
	}
	v, err := read()
	v = strings.TrimSpace(v)
	if err != nil || v == "" || !versionNewer(v, own) {
		return nil
	}
	return []string{fmt.Sprintf("Version %s was installed. Restart to use it.", strings.TrimPrefix(v, "v"))}
}

// crashExiter is the part of the model that reports an Error_Screen exit.
type crashExiter interface {
	CrashExit() (logPath, report string)
}

// crashExitLines returns the lines printed after the terminal is restored when
// the user quit from the Error_Screen (Requirement 21.113, 14.4): the log file
// path, or the report itself when the file cannot be written. It returns
// nothing when the TUI did not crash.
func crashExitLines(m crashExiter) []string {
	path, report := m.CrashExit()
	switch {
	case path != "":
		return []string{"bellu tui crashed", "log: " + path}
	case report != "":
		return []string{"bellu tui crashed (log could not be written):", strings.TrimRight(report, "\n")}
	}
	return nil
}
