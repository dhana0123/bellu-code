// Command clientgen writes the typed web client from the API_Contract.
//
// Usage: go run ./tools/clientgen [-in api/openapi.json] [-out web/packages/client] [-check]
//
// It reads the OpenAPI document and writes, under -out:
//
//	src/gen/types.ts, decode.ts, operations.ts, events.ts
//	test/arbitraries.gen.ts
//
// Every file starts with a fixed header and nothing depends on time, so two
// runs give identical bytes. -check generates into memory, compares with the
// files on disk and exits 1 naming each file that differs or is missing.
// Invalid input (an unknown $ref, an unsupported schema keyword, ...) exits 1
// with the JSON pointer of the first bad entry and writes nothing.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("clientgen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	in := fs.String("in", "api/openapi.json", "OpenAPI document")
	out := fs.String("out", "web/packages/client", "client package directory")
	check := fs.Bool("check", false, "compare the generated files with the files on disk instead of writing")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	raw, err := os.ReadFile(*in)
	if err != nil {
		fmt.Fprintln(stderr, "clientgen:", err)
		return 1
	}
	files, err := generate(raw)
	if err != nil {
		fmt.Fprintf(stderr, "clientgen: %s: %v\n", *in, err)
		return 1
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)

	if *check {
		bad := 0
		for _, name := range names {
			path := filepath.Join(*out, name)
			cur, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(cur, files[name]) {
				fmt.Fprintf(stderr, "clientgen: %s differs from the contract; run go run ./tools/clientgen\n", path)
				bad++
			}
		}
		if bad > 0 {
			return 1
		}
		return 0
	}
	for _, name := range names {
		path := filepath.Join(*out, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			fmt.Fprintln(stderr, "clientgen:", err)
			return 1
		}
		if err := os.WriteFile(path, files[name], 0o644); err != nil {
			fmt.Fprintln(stderr, "clientgen:", err)
			return 1
		}
		fmt.Fprintln(stdout, "wrote", path)
	}
	return 0
}
