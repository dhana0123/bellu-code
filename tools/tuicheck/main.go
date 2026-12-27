// Command tuicheck runs the terminal UI repository checks: forbidden and parity.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/check/forbidden"
	"github.com/dhana0123/bellu-code/internal/tui/check/keymap"
	"github.com/dhana0123/bellu-code/internal/tui/check/parity"
)

type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: tuicheck forbidden [--mode=fast|full] [--root=DIR] [--binary=PATH] [--archive=PATH]... | parity [--report] | keymap [--write]")
		return 2
	}
	switch args[0] {
	case "forbidden":
		return runForbidden(args[1:])
	case "keymap":
		if len(args) > 1 && args[1] == "--write" {
			if err := keymap.Write("."); err != nil {
				fmt.Fprintln(os.Stderr, "tuicheck keymap:", err)
				return 2
			}
			fmt.Println("wrote " + keymap.RefPath)
			return 0
		}
		return keymap.Main(".", os.Stdout, os.Stderr)
	case "parity":
		if len(args) > 1 && args[1] == "--report" {
			if err := parity.WriteReport("."); err != nil {
				fmt.Fprintln(os.Stderr, "tuicheck parity:", err)
				return 2
			}
			fmt.Println("wrote " + parity.ReportPath)
			return 0
		}
		return parity.Main(".", os.Stdout, os.Stderr)
	}
	fmt.Fprintf(os.Stderr, "tuicheck: unknown subcommand %q\n", args[0])
	return 2
}

func runForbidden(args []string) int {
	fs := flag.NewFlagSet("forbidden", flag.ContinueOnError)
	mode := fs.String("mode", "fast", "fast or full")
	root := fs.String("root", ".", "repository root")
	binary := fs.String("binary", "", "prebuilt bellu executable (full mode)")
	var archives listFlag
	fs.Var(&archives, "archive", "release archive to scan (full mode, repeatable)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	var res forbidden.Result
	var err error
	switch *mode {
	case "fast":
		res, err = forbidden.Scan(ctx, forbidden.Options{Root: *root})
	case "full":
		fo := forbidden.FullOptions{Options: forbidden.Options{Root: *root, Mode: forbidden.Full}, Binary: *binary}
		if len(archives) > 0 {
			fo.Archives = archives
		}
		res, err = forbidden.ScanFull(ctx, fo)
	default:
		fmt.Fprintf(os.Stderr, "tuicheck: unknown mode %q\n", *mode)
		return 2
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "tuicheck:", err)
		return 2
	}
	for _, m := range res.Matches {
		if m.Where == "content" && (strings.Contains(m.Target, "!") || m.Target == "bellu executable" || m.Target == "bellu tui --help") {
			fmt.Printf("%s@%d\n", m.Target, m.Offset)
		} else {
			fmt.Println(m)
		}
	}
	for _, u := range res.Unreadable {
		fmt.Fprintln(os.Stderr, "unreadable:", u)
	}
	return res.ExitCode()
}
