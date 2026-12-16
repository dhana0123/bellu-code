// Command checkforbidden fails the build when a git-tracked file contains any
// forbidden project name (Requirements 15.6, 15.7, 15.8).
//
// Usage: checkforbidden [-config file] [-root dir]
//
// The configuration lists one name or spelling per line; blank lines and lines
// starting with '#' are ignored. Every git-tracked file under the root is
// scanned case-insensitively, except the configuration file itself. Matches are
// reported as "<path>:<line>" and never include the matched line. The command
// exits 1 on matches and 2 when the configuration is missing, empty or
// unreadable or the file list cannot be read.
package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// defaultConfig is relative to the services/bellud directory.
const defaultConfig = "script/checkforbidden/names.txt"

type match struct {
	Path string
	Line int
}

func (m match) String() string { return fmt.Sprintf("%s:%d", m.Path, m.Line) }

// loadNames reads the configuration and returns the lower-cased names.
func loadNames(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("check configuration unreadable: %w", err)
	}
	var names []string
	for _, l := range strings.Split(string(data), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		names = append(names, strings.ToLower(l))
	}
	if len(names) == 0 {
		return nil, errors.New("check configuration has no names")
	}
	return names, nil
}

// trackedFiles lists git-tracked files (paths relative to root).
func trackedFiles(root string) ([]string, error) {
	out, err := exec.Command("git", "-C", root, "ls-files", "-z").Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files: %w", err)
	}
	var files []string
	for _, f := range bytes.Split(out, []byte{0}) {
		if len(f) > 0 {
			files = append(files, string(f))
		}
	}
	return files, nil
}

// scan returns every line in files (under root) containing a name. Tracked
// files missing from the work tree are skipped.
func scan(root string, files, names []string, skip string) ([]match, error) {
	var found []match
	for _, rel := range files {
		abs := filepath.Join(root, rel)
		if skip != "" && abs == skip {
			continue
		}
		f, err := os.Open(abs)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("read %s: %w", rel, err)
		}
		r := bufio.NewReaderSize(f, 64*1024)
		for n := 1; ; n++ {
			line, rerr := r.ReadBytes('\n')
			lower := strings.ToLower(string(line))
			for _, name := range names {
				if strings.Contains(lower, name) {
					found = append(found, match{rel, n})
					break
				}
			}
			if rerr != nil {
				if !errors.Is(rerr, io.EOF) {
					f.Close()
					return nil, fmt.Errorf("read %s: %w", rel, rerr)
				}
				break
			}
		}
		f.Close()
	}
	sort.SliceStable(found, func(i, j int) bool {
		if found[i].Path != found[j].Path {
			return found[i].Path < found[j].Path
		}
		return found[i].Line < found[j].Line
	})
	return found, nil
}

// check runs the whole check and returns the matches.
func check(root, config string) ([]match, error) {
	names, err := loadNames(config)
	if err != nil {
		return nil, err
	}
	files, err := trackedFiles(root)
	if err != nil {
		return nil, err
	}
	skip, _ := filepath.Abs(config)
	return scan(root, files, names, skip)
}

func main() {
	root := flag.String("root", "", "git work tree to scan (default: repository containing the working directory)")
	config := flag.String("config", defaultConfig, "forbidden-name configuration file")
	flag.Parse()
	if *root == "" {
		out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
		if err != nil {
			fmt.Fprintln(os.Stderr, "forbidden-name check: not in a git work tree")
			os.Exit(2)
		}
		*root = strings.TrimSpace(string(out))
	}
	cfg, _ := filepath.Abs(*config)
	found, err := check(*root, cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "forbidden-name check:", err)
		os.Exit(2)
	}
	for _, m := range found {
		fmt.Println("FAIL", m)
	}
	if len(found) > 0 {
		os.Exit(1)
	}
	fmt.Println("forbidden-name check OK")
}
