package main

import (
	"errors"
	"fmt"
	"github.com/dhana0123/bellu-code/internal/tui/term"
	"io"
	"os"
	"strings"
)

// Exit codes of the Bellu_CLI.
const (
	exitOK      = 0
	exitFailure = 1 // runtime failure: the cause is on stderr
	exitUsage   = 2 // unknown command or bad flag: error and help on stderr
)

// cliEnv carries the process inputs of the dispatcher, so tests can run it
// without touching the process.
type cliEnv struct {
	stdout io.Writer
	stderr io.Writer
	getenv func(string) string
	// interactive reports whether stdin and stdout are terminals. With no
	// command, an interactive run opens the terminal UI; nil means no.
	interactive func() bool
}

// usageError marks a command line the user got wrong. The dispatcher prints
// the error with the help and exits 2.
type usageError struct{ msg string }

func (e *usageError) Error() string { return e.msg }

func usagef(format string, a ...any) error { return &usageError{fmt.Sprintf(format, a...)} }

// command is one top-level Bellu_CLI command. run returns an exit code only
// through the error: a *usageError means 2, any other error means 1.
type command struct {
	name string
	run  func(args []string, env cliEnv) error
}

// helpLine is one line of the help output.
type helpLine struct{ usage, summary string }

// helpLines lists every command with a one-line description (Requirement 17.2).
var helpLines = []helpLine{
	{"serve [--hostname HOST] [--port PORT]", "Start the Bellu Code server and the web app"},
	{"open [--hostname HOST] [--port PORT]", "Open the web app of the running server in the default browser"},
	{"tui [--url URL] [--session ID | --continue] [--prompt TEXT] [--model P/M] [--agent NAME]", "Open the Bellu Code terminal interface"},
	{"code-graph build [flags] REPO", "Build the code graph of a repository checkout into Bellu_Graph"},
	{"update check", "Check whether a newer version is available"},
	{"update install", "Download, verify and install the newest version"},
	{"intel login|status|logout [--server URL]", "Sign in to Bellu Intel on the running server, show or end the connection"},
	{"cve update|status|import", "Update, inspect or import the CVE database"},
	{"security scan|findings|sbom|cve", "Scan a target and read findings, SBOMs and CVE data from a running server"},
	{"version", "Print the installed version"},
	{"help", "Show this help"},
}

// commands is the dispatch table. Later tasks replace codeGraphCommand and
// updateCommand with their implementations.
var commands = []command{
	{"serve", func(a []string, e cliEnv) error { return serve(a, e.stdout) }},
	{"open", openCommand},
	{"tui", tuiCommand},
	{"code-graph", codeGraphCommand},
	{"update", updateCommand},
	{"intel", intelCommand},
	{"cve", cveRunCommand},
	{"version", versionCommand},
}

// cveRunCommand runs `bellu cve update|status|import`.
func cveRunCommand(args []string, _ cliEnv) error {
	err := runCVE(args)
	if err != nil && strings.Contains(err.Error(), "usage: bellud cve") {
		return &usageError{strings.ReplaceAll(err.Error(), "bellud", "bellu")}
	}
	return err
}

// helpText returns the help output.
func helpText() string {
	var b strings.Builder
	b.WriteString("Bellu Code\n\nUsage: bellu [command] [flags]\n\nRun bellu with no command to open the terminal UI.\n\nCommands:\n")
	w := 0
	for _, l := range helpLines {
		w = max(w, len(l.usage))
	}
	for _, l := range helpLines {
		fmt.Fprintf(&b, "  %-*s  %s\n", w, l.usage, l.summary)
	}
	return b.String()
}

// runCLI dispatches one command line and returns the process exit code.
func runCLI(args []string, env cliEnv) int {
	if len(args) == 0 {
		if env.interactive == nil || !env.interactive() {
			return failUsage(env, "missing command")
		}
		args = []string{"tui"} // `bellu` alone opens the terminal UI
	}
	name := args[0]
	switch name {
	case "help", "-h", "--help":
		fmt.Fprint(env.stdout, helpText())
		return exitOK
	case "security":
		return runSecurity(args[1:], securityEnv{getenv: env.getenv, stdout: env.stdout, stderr: env.stderr})
	}
	for _, c := range commands {
		if c.name != name {
			continue
		}
		err := c.run(args[1:], env)
		var ue *usageError
		switch {
		case err == nil:
			return exitOK
		case errors.Is(err, errSilent):
			return exitFailure
		case errors.As(err, &ue):
			return failUsage(env, ue.msg)
		default:
			fmt.Fprintln(env.stderr, "error:", err)
			return exitFailure
		}
	}
	return failUsage(env, fmt.Sprintf("unknown command %q", name))
}

// failUsage writes the error and the help to stderr and returns exit code 2.
func failUsage(env cliEnv, msg string) int {
	fmt.Fprintln(env.stderr, "error:", msg)
	fmt.Fprintln(env.stderr)
	fmt.Fprint(env.stderr, helpText())
	return exitUsage
}

func processEnv() cliEnv {
	return cliEnv{stdout: os.Stdout, stderr: os.Stderr, getenv: os.Getenv,
		interactive: func() bool { return term.IsTerminal(os.Stdin) && term.IsTerminal(os.Stdout) }}
}
