package codegraph

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/go-git/go-git/v5/plumbing/format/gitignore"
)

// File is one source file found by Walk. Path is relative to the repository
// root and uses forward slashes.
type File struct {
	Path   string
	SHA256 string
	Size   int64
}

// SkippedFile records a file that could not be read, with the cause.
type SkippedFile struct {
	Path  string
	Cause string
}

// skipDirs are directory names never walked, whatever .gitignore says.
var skipDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"__pycache__":  true,
	".venv":        true,
	".hg":          true,
	".svn":         true,
}

// Walk lists the regular files under root, honouring .gitignore files found
// on the way, and returns them sorted by path with a SHA256 per file. Symlinks
// are not followed. A file that cannot be read is reported in the skipped list
// and does not fail the walk; an unreadable root or a cancelled context does.
func Walk(ctx context.Context, root string) ([]File, []SkippedFile, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, nil, fmt.Errorf("codegraph: walk %s: %w", root, err)
	}
	if !info.IsDir() {
		return nil, nil, fmt.Errorf("codegraph: walk %s: not a directory", root)
	}

	var (
		files   []File
		skipped []SkippedFile
	)
	if err := walkDir(ctx, root, nil, nil, &files, &skipped); err != nil {
		return nil, nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	sort.Slice(skipped, func(i, j int) bool { return skipped[i].Path < skipped[j].Path })
	return files, skipped, nil
}

// walkDir reads one directory. domain is the directory path split into
// components relative to the root; patterns holds the ignore patterns of all
// ancestor directories plus this one.
func walkDir(ctx context.Context, root string, domain []string, inherited []gitignore.Pattern, files *[]File, skipped *[]SkippedFile) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dir := filepath.Join(append([]string{root}, domain...)...)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if len(domain) == 0 {
			return fmt.Errorf("codegraph: walk %s: %w", root, err)
		}
		*skipped = append(*skipped, SkippedFile{Path: strings.Join(domain, "/"), Cause: err.Error()})
		return nil
	}

	patterns := inherited
	if local, err := readIgnoreFile(filepath.Join(dir, ".gitignore"), domain); err == nil && len(local) > 0 {
		patterns = append(append([]gitignore.Pattern(nil), inherited...), local...)
	}
	matcher := gitignore.NewMatcher(patterns)

	for _, e := range entries {
		name := e.Name()
		path := append(append([]string(nil), domain...), name)
		rel := strings.Join(path, "/")
		switch {
		case e.Type()&fs.ModeSymlink != 0:
			continue
		case e.IsDir():
			if skipDirs[name] || matcher.Match(path, true) {
				continue
			}
			if err := walkDir(ctx, root, path, patterns, files, skipped); err != nil {
				return err
			}
		case e.Type().IsRegular():
			if matcher.Match(path, false) {
				continue
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			sum, size, err := hashFile(filepath.Join(root, filepath.FromSlash(rel)))
			if err != nil {
				*skipped = append(*skipped, SkippedFile{Path: rel, Cause: err.Error()})
				continue
			}
			*files = append(*files, File{Path: rel, SHA256: sum, Size: size})
		}
	}
	return nil
}

func readIgnoreFile(path string, domain []string) ([]gitignore.Pattern, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	var out []gitignore.Pattern
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.HasPrefix(line, "#") || strings.TrimSpace(line) == "" {
			continue
		}
		out = append(out, gitignore.ParsePattern(line, domain))
	}
	return out, sc.Err()
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
