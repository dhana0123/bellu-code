package forbidden

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// FullOptions configures ScanFull.
type FullOptions struct {
	Options
	Binary   string   // compiled bellu executable; built from ./cmd/bellu into a temp dir when empty
	Archives []string // release archives (.zip, .tar.gz, .tgz); when nil, dist/*.zip and dist/*.tar.gz under Root
}

// ScanFull runs the fast scan, then scans the compiled executable, the output
// of `bellu tui --help` and the entries of each release archive. Unreadable
// targets are recorded and scanning continues.
func ScanFull(ctx context.Context, o FullOptions) (Result, error) {
	res, err := Scan(ctx, o.Options)
	if err != nil {
		return res, err
	}
	add := func(target string, hits []Hit) {
		for _, h := range hits {
			res.Matches = append(res.Matches, Match{Target: target, Where: "content", Line: h.Line, Offset: h.Offset})
		}
	}
	bad := func(target string, err error) {
		res.Unreadable = append(res.Unreadable, Unreadable{target, err.Error()})
	}

	bin := o.Binary
	if bin == "" {
		dir, err := os.MkdirTemp("", "tuicheck-")
		if err != nil {
			bad("bellu executable", err)
		} else {
			defer os.RemoveAll(dir)
			bin = filepath.Join(dir, "bellu")
			cmd := exec.CommandContext(ctx, "go", "build", "-o", bin, "./cmd/bellu")
			cmd.Dir = o.Root
			if out, err := cmd.CombinedOutput(); err != nil {
				bad("bellu executable", fmt.Errorf("go build ./cmd/bellu: %v: %s", err, strings.TrimSpace(string(out))))
				bin = ""
			}
		}
	}
	if bin != "" {
		const target = "bellu executable"
		if f, err := os.Open(bin); err != nil {
			bad(target, err)
		} else {
			hits, err := ScanReader(f)
			f.Close()
			add(target, hits)
			if err != nil {
				bad(target, err)
			}
			res.Files++
		}

		var out bytes.Buffer
		cmd := exec.CommandContext(ctx, bin, "tui", "--help")
		cmd.Stdout, cmd.Stderr = &out, &out
		if err := cmd.Run(); err != nil {
			bad("bellu tui --help", err)
		}
		hits, _ := ScanReader(&out)
		add("bellu tui --help", hits)
	}

	archives := o.Archives
	if archives == nil {
		for _, g := range []string{"dist/*.zip", "dist/*.tar.gz", "dist/*.tgz"} {
			m, _ := filepath.Glob(filepath.Join(o.Root, g))
			archives = append(archives, m...)
		}
	}
	for _, a := range archives {
		name := filepath.Base(a)
		ms, err := scanArchive(a, name)
		res.Matches = append(res.Matches, ms...)
		res.Files++
		if err != nil {
			bad(name, err)
		}
	}
	return res, nil
}

// scanArchive scans entry names and contents; matches are reported as
// "archive!entry" with the byte offset inside the entry.
func scanArchive(path, name string) ([]Match, error) {
	var ms []Match
	entry := func(e string, r io.Reader) error {
		t := name + "!" + e
		if scanPattern().MatchString(e) {
			ms = append(ms, Match{Target: t, Where: "name"})
		}
		hits, err := ScanReader(r)
		for _, h := range hits {
			ms = append(ms, Match{Target: t, Where: "content", Line: h.Line, Offset: h.Offset})
		}
		return err
	}
	lower := strings.ToLower(path)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		zr, err := zip.OpenReader(path)
		if err != nil {
			return ms, err
		}
		defer zr.Close()
		var first error
		for _, f := range zr.File {
			if f.FileInfo().IsDir() {
				continue
			}
			rc, err := f.Open()
			if err == nil {
				err = entry(f.Name, rc)
				rc.Close()
			}
			if err != nil && first == nil {
				first = fmt.Errorf("%s: %w", f.Name, err)
			}
		}
		return ms, first
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		f, err := os.Open(path)
		if err != nil {
			return ms, err
		}
		defer f.Close()
		gz, err := gzip.NewReader(f)
		if err != nil {
			return ms, err
		}
		tr := tar.NewReader(gz)
		for {
			h, err := tr.Next()
			if err == io.EOF {
				return ms, nil
			}
			if err != nil {
				return ms, err
			}
			if h.Typeflag != tar.TypeReg {
				continue
			}
			if err := entry(h.Name, tr); err != nil {
				return ms, fmt.Errorf("%s: %w", h.Name, err)
			}
		}
	}
	return ms, fmt.Errorf("unsupported archive type")
}
