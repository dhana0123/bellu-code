package migrate

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/migrate/legacynames"
)

// ReportFileName is the migration report written into the Bellu folder.
const ReportFileName = "migration-report.json"

// Status is the result of migrating one location.
type Status string

const (
	StatusNoLegacy      Status = "no-legacy"      // no legacy folder at this location
	StatusAlreadyDone   Status = "already-done"   // done-marker present (Requirement 19.11)
	StatusSkippedExists Status = "skipped-exists" // Bellu folder exists (Requirement 19.2)
	StatusMigrated      Status = "migrated"
	StatusFailed        Status = "failed" // Requirement 19.10
)

// Outcome describes what happened at one location.
type Outcome struct {
	Status     Status
	Target     string
	ReportPath string // set when unconverted keys were written
	Err        error  // set when Status is StatusFailed
}

// Options configures the migrator.
type Options struct {
	// StateDir is the Bellu data folder; done-markers live in
	// <StateDir>/migration/. Required.
	StateDir string
	// Logger receives the log lines. Nil discards them.
	Logger *slog.Logger
	// Validate checks converted keys against the Bellu config schema; keys it
	// rejects go to the migration report. Nil accepts every renamed key.
	Validate Validator
	// PID names the temp folder. Zero uses os.Getpid.
	PID int
}

func (o Options) logger() *slog.Logger {
	if o.Logger == nil {
		return slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return o.Logger
}

func (o Options) pid() int {
	if o.PID != 0 {
		return o.PID
	}
	return os.Getpid()
}

// MigrateProject migrates the legacy project folders under projectRoot into
// <projectRoot>/.bellu.
func MigrateProject(projectRoot string, o Options) Outcome {
	dirs := legacynames.LegacyProjectDirs()
	// The old fork folder is newer than the upstream one; its files win a
	// name collision, so it is listed first.
	sort.SliceStable(dirs, func(i, j int) bool {
		return dirs[i] == legacyForkDir() && dirs[j] != legacyForkDir()
	})
	legacy := make([]string, len(dirs))
	for i, d := range dirs {
		legacy[i] = filepath.Join(projectRoot, d)
	}
	return migrateLocation(legacy, filepath.Join(projectRoot, legacynames.BelluProjectDir), o)
}

// MigrateGlobal migrates <configHome>/<old fork folder> into
// <configHome>/bellu. Sessions and credentials are not handled here.
func MigrateGlobal(configHome string, o Options) Outcome {
	return migrateLocation(
		[]string{filepath.Join(configHome, legacynames.GlobalConfigDirName)},
		filepath.Join(configHome, legacynames.BelluGlobalDirName), o)
}

func legacyForkDir() string {
	for d := range legacynames.ProjectDirs() {
		if strings.HasPrefix(d, "."+legacynames.GlobalConfigDirName) {
			return d
		}
	}
	return ""
}

// fileError carries the path that made a migration step fail.
type fileError struct {
	Path string
	Err  error
}

func (e *fileError) Error() string { return fmt.Sprintf("%s: %v", e.Path, e.Err) }
func (e *fileError) Unwrap() error { return e.Err }

func markerPath(stateDir, target string) string {
	abs, err := filepath.Abs(target)
	if err != nil {
		abs = target
	}
	sum := sha256.Sum256([]byte(abs))
	return filepath.Join(stateDir, "migration", hex.EncodeToString(sum[:8])+".done")
}

func writeMarker(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte("done\n"), 0o644)
}

func migrateLocation(legacy []string, target string, o Options) Outcome {
	log := o.logger()
	out := Outcome{Target: target}
	marker := markerPath(o.StateDir, target)

	if _, err := os.Stat(marker); err == nil {
		out.Status = StatusAlreadyDone
		return out
	}
	var present []string
	for _, l := range legacy {
		if st, err := os.Stat(l); err == nil && st.IsDir() {
			present = append(present, l)
		}
	}
	if len(present) == 0 {
		out.Status = StatusNoLegacy
		return out
	}

	if _, err := os.Stat(target); err == nil {
		log.Info("config migration skipped: Bellu folder exists", "legacy", present[0], "target", target)
		if err := writeMarker(marker); err != nil {
			log.Error("config migration: cannot write done-marker", "file", marker, "error", err)
		}
		out.Status = StatusSkippedExists
		return out
	}

	tmp := fmt.Sprintf("%s.migrating-%d", target, o.pid())
	_ = os.RemoveAll(tmp)
	report, err := copyLegacy(present, tmp, log, o.Validate)
	if err == nil && len(report) > 0 {
		rp := filepath.Join(tmp, ReportFileName)
		err = writeReport(rp, report)
		if err != nil {
			err = &fileError{Path: rp, Err: err}
		} else {
			out.ReportPath = filepath.Join(target, ReportFileName)
		}
	}
	if err == nil {
		if err = os.MkdirAll(filepath.Dir(target), 0o755); err == nil {
			if err = os.Rename(tmp, target); err != nil {
				err = &fileError{Path: target, Err: err}
			}
		} else {
			err = &fileError{Path: filepath.Dir(target), Err: err}
		}
	}
	if err != nil {
		_ = os.RemoveAll(tmp)
		var fe *fileError
		file := present[0]
		if errors.As(err, &fe) {
			file = fe.Path
		}
		log.Error("config migration failed; continuing with defaults", "file", file, "error", err)
		out.Status = StatusFailed
		out.Err = err
		out.ReportPath = ""
		return out
	}
	if err := writeMarker(marker); err != nil {
		log.Error("config migration: cannot write done-marker", "file", marker, "error", err)
	}
	if out.ReportPath != "" {
		log.Warn("config migration left keys unconverted", "report", out.ReportPath)
	}
	log.Info("config migrated", "target", target)
	out.Status = StatusMigrated
	return out
}

func writeReport(path string, items []Unconverted) error {
	b, err := json.MarshalIndent(struct {
		Unconverted []Unconverted `json:"unconverted"`
	}{items}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

// copyLegacy copies every legacy folder into dst. Earlier folders win a name
// collision. Legacy files are only read.
func copyLegacy(srcs []string, dst string, log *slog.Logger, v Validator) ([]Unconverted, error) {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return nil, &fileError{Path: dst, Err: err}
	}
	var report []Unconverted
	for _, src := range srcs {
		r, err := copyTree(src, dst, "", log, v)
		if err != nil {
			return nil, err
		}
		report = append(report, r...)
	}
	return report, nil
}

func copyTree(srcRoot, dstRoot, rel string, log *slog.Logger, v Validator) ([]Unconverted, error) {
	srcDir := filepath.Join(srcRoot, rel)
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return nil, &fileError{Path: srcDir, Err: err}
	}
	var report []Unconverted
	for _, e := range entries {
		srcPath := filepath.Join(srcDir, e.Name())
		info, err := os.Stat(srcPath) // follows symlinks to regular files
		if err != nil {
			return nil, &fileError{Path: srcPath, Err: err}
		}
		if info.IsDir() {
			if e.Type()&fs.ModeSymlink != 0 {
				log.Warn("config migration: skipping symlinked folder", "file", srcPath)
				continue
			}
			if err := os.MkdirAll(filepath.Join(dstRoot, rel, e.Name()), 0o755); err != nil {
				return nil, &fileError{Path: filepath.Join(dstRoot, rel, e.Name()), Err: err}
			}
			r, err := copyTree(srcRoot, dstRoot, filepath.Join(rel, e.Name()), log, v)
			if err != nil {
				return nil, err
			}
			report = append(report, r...)
			continue
		}
		if !info.Mode().IsRegular() {
			continue
		}
		name := e.Name()
		isConfig := false
		if mapped, ok := legacynames.ConfigFiles()[name]; ok {
			name, isConfig = mapped, true
		}
		dstPath := filepath.Join(dstRoot, rel, name)
		if _, err := os.Lstat(dstPath); err == nil {
			log.Info("config migration: name already taken, not copying", "file", srcPath, "as", dstPath)
			continue
		}
		data, err := readOnly(srcPath)
		if err != nil {
			return nil, &fileError{Path: srcPath, Err: err}
		}
		mode := info.Mode().Perm()
		if isConfig {
			conv, r, err := convertConfig(srcPath, data, v)
			if err != nil {
				return nil, &fileError{Path: srcPath, Err: err}
			}
			data = conv
			report = append(report, r...)
		}
		if err := os.WriteFile(dstPath, data, mode); err != nil {
			return nil, &fileError{Path: dstPath, Err: err}
		}
	}
	return report, nil
}

func readOnly(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}
