package composerui

import (
	"os"
	"path/filepath"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
)

// FileFrecency adapts the frecency.json state file to composer.FrecencySource
// (Requirements 22.73 and 22.74). Dir is the folder the Core paths are relative
// to; the entries hold absolute paths.
type FileFrecency struct {
	File *statefiles.Frecency
	Dir  string
	Now  func() time.Time // nil uses time.Now
}

var _ composer.FrecencySource = (*FileFrecency)(nil)

func (f *FileFrecency) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

func (f *FileFrecency) abs(p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(f.Dir, p)
}

// Score implements composer.FrecencySource.
func (f *FileFrecency) Score(path string) float64 {
	e, ok := f.File.Get(f.abs(path))
	if !ok {
		return 0
	}
	return composer.FrecencyScore(e.Frequency, e.LastOpen, f.now().UnixMilli())
}

// Record implements composer.FrecencySource.
func (f *FileFrecency) Record(path string) {
	f.File.Record(f.abs(path), f.now().UnixMilli())
}

// InstallFrecency makes the Composer completions and the search Dialog rank and
// record files with the store's frecency.json. dir "" uses the working folder.
func InstallFrecency(files *statefiles.Store, dir string) {
	if files == nil {
		composer.SetFrecency(nil)
		return
	}
	composer.SetFrecency(&FileFrecency{File: files.Frecency(), Dir: workDir(dir)})
}

func workDir(dir string) string {
	if dir == "" {
		dir, _ = os.Getwd()
	}
	return dir
}

// RankItems orders file items by frecency and appends the directory rows
// derived from the same Core paths (Requirement 22.75).
func RankItems(paths []string, query string) []composer.Item {
	ranked := composer.RankPaths(paths)
	dirs := composer.DirRows(paths, query)
	if room := composer.PopupLimit - len(dirs); len(ranked) > room {
		ranked = ranked[:room] // the directory rows stay inside the popup cap
	}
	items := make([]composer.Item, 0, len(ranked)+len(dirs))
	for _, p := range ranked {
		items = append(items, composer.Item{Name: p, Kind: "file"})
	}
	for _, d := range dirs {
		items = append(items, composer.Item{Name: d, Kind: composer.DirKind})
	}
	return items
}
