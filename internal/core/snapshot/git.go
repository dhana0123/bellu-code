package snapshot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/dhana0123/bellu-code/internal/proc"
)

// allowed is the only set of git subcommands the store runs. None of them
// changes refs, and every one runs against the shadow repository: the
// user's repository is never touched.
var allowed = map[string]bool{
	"init": true, "add": true, "write-tree": true, "read-tree": true,
	"diff-tree": true, "diff": true, "ls-tree": true, "cat-file": true,
	"checkout": true, "ls-files": true, "count-objects": true,
	"pack-objects": true, "prune-packed": true, "config": true,
}

// git builds and runs one git command against the shadow repository. It is
// the single place where commands are built (safety rules 1 and 3).
type git struct {
	bin     string
	gitDir  string // <DataDir>/repo, outside the work tree
	index   string // <DataDir>/index
	cfgFile string // <DataDir>/gitconfig
	root    string // the project work tree
}

// errUnsafe means the shadow git dir would be inside the work tree.
var errUnsafe = errors.New("snapshot: shadow repository must be outside the project")

func newGit(bin, dataDir, root string) (*git, error) {
	g := &git{
		bin: bin, root: root,
		gitDir:  filepath.Join(dataDir, "repo"),
		index:   filepath.Join(dataDir, "index"),
		cfgFile: filepath.Join(dataDir, "gitconfig"),
	}
	if inside(g.gitDir, root) {
		return nil, errUnsafe
	}
	return g, nil
}

// inside reports whether path is root or below it.
func inside(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (g *git) env() []string {
	keep := []string{}
	for _, kv := range os.Environ() {
		// Drop every inherited GIT_* variable so nothing can point the
		// command at the user's repository.
		if strings.HasPrefix(kv, "GIT_") {
			continue
		}
		keep = append(keep, kv)
	}
	return append(keep,
		"GIT_DIR="+g.gitDir,
		"GIT_WORK_TREE="+g.root,
		"GIT_INDEX_FILE="+g.index,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+g.cfgFile,
		"GIT_TERMINAL_PROMPT=0",
		"GIT_OPTIONAL_LOCKS=0",
	)
}

// run runs `git <args>` in the work tree with stdin and returns stdout.
func (g *git) run(ctx context.Context, stdin []byte, args ...string) ([]byte, error) {
	if len(args) == 0 || !allowed[args[0]] {
		return nil, fmt.Errorf("snapshot: git %v is not allowed", args)
	}
	full := append([]string{
		"--git-dir=" + g.gitDir, "--work-tree=" + g.root,
		"-c", "core.hooksPath=" + os.DevNull,
		"-c", "gc.auto=0", "-c", "gc.autoDetach=false",
		"-c", "core.autocrlf=false", "-c", "core.safecrlf=false",
		"-c", "core.quotepath=false",
		"-c", "user.name=bellu", "-c", "user.email=bellu@localhost",
	}, args...)
	cmd := exec.CommandContext(ctx, g.bin, full...)
	cmd.Dir = g.root
	cmd.Env = g.env()
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	proc.Hide(cmd)
	if err := cmd.Run(); err != nil {
		return out.Bytes(), fmt.Errorf("snapshot: git %s: %v: %s", args[0], err, strings.TrimSpace(errb.String()))
	}
	return out.Bytes(), nil
}
