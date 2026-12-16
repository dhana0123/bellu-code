package main

import "fmt"

// versionCommand prints the installed version (Requirement 17.6). The value
// is set at build time with -ldflags "-X main.version=...".
func versionCommand(args []string, env cliEnv) error {
	if len(args) > 0 {
		return usagef("unexpected argument %q", args[0])
	}
	fmt.Fprintln(env.stdout, version)
	return nil
}
