package theme

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// FileError is a custom theme failure that names the file.
type FileError struct {
	File string
	Err  error
}

func (e *FileError) Error() string { return fmt.Sprintf("theme file %s: %v", e.File, e.Err) }
func (e *FileError) Unwrap() error { return e.Err }

// LoadFile loads a custom theme in the Bellu schema. Tokens it omits take the
// Bellu value for the same mode. Any failure returns a *FileError.
func LoadFile(path string) (*Theme, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, &FileError{path, err}
	}
	f, err := Parse(data)
	if err != nil {
		return nil, &FileError{path, err}
	}
	if err := validateHex(f); err != nil {
		return nil, &FileError{path, err}
	}
	base, err := Parse(belluJSON)
	if err != nil {
		return nil, &FileError{path, err}
	}
	merged := &File{
		Name:  f.Name,
		ID:    f.ID,
		Light: overlay(base.Light, f.Light),
		Dark:  overlay(base.Dark, f.Dark),
	}
	if merged.Name == "" {
		merged.Name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	if merged.ID == "" {
		merged.ID = merged.Name
	}
	t, err := Resolve(merged)
	if err != nil {
		return nil, &FileError{path, err}
	}
	return t, nil
}

// overlay puts the custom values over the base. A token the custom file defines
// replaces that token in every base section, so a custom palette value is not
// hidden by a Bellu override of the same name.
func overlay(base, custom rawMode) rawMode {
	out := rawMode{Palette: map[string]string{}, Overrides: map[string]string{}, V2Overrides: map[string]string{}}
	defined := map[string]bool{}
	for _, m := range []map[string]string{custom.Palette, custom.Overrides, custom.V2Overrides} {
		for k := range m {
			defined[k] = true
		}
	}
	copyMissing := func(dst, src map[string]string) {
		for k, v := range src {
			if !defined[k] {
				dst[k] = v
			}
		}
	}
	copyMissing(out.Palette, base.Palette)
	copyMissing(out.Overrides, base.Overrides)
	copyMissing(out.V2Overrides, base.V2Overrides)
	for k, v := range custom.Palette {
		out.Palette[k] = v
	}
	for k, v := range custom.Overrides {
		out.Overrides[k] = v
	}
	for k, v := range custom.V2Overrides {
		out.V2Overrides[k] = v
	}
	return out
}

// validateHex rejects values that are meant as colors but are not valid hex.
// Palette and override values must be hex, var(--x) or rgba(...); v2Overrides
// also carries CSS values that are not colors, so only values starting with
// '#' are checked there.
func validateHex(f *File) error {
	for _, m := range []struct {
		name string
		raw  rawMode
	}{{"light", f.Light}, {"dark", f.Dark}} {
		for _, sec := range []struct {
			strict bool
			vals   map[string]string
		}{{true, m.raw.Palette}, {true, m.raw.Overrides}, {false, m.raw.V2Overrides}} {
			keys := make([]string, 0, len(sec.vals))
			for k := range sec.vals {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				v := strings.TrimSpace(sec.vals[k])
				switch {
				case strings.HasPrefix(v, "#"):
					if _, err := ParseHex(v); err != nil {
						return fmt.Errorf("%s token %q: %w", m.name, k, err)
					}
				case strings.HasPrefix(v, "var(--"), strings.HasPrefix(v, "rgba("):
				case sec.strict:
					return fmt.Errorf("%s token %q: invalid hex color %q", m.name, k, v)
				}
			}
		}
	}
	return nil
}

// LoadDir loads every *.json file in dir. Themes are returned sorted by name;
// files that fail are reported in errs, each naming its file. A missing
// directory yields no themes and no errors.
func LoadDir(dir string) (themes []*Theme, paths map[string]string, errs []error) {
	paths = map[string]string{}
	ents, err := os.ReadDir(dir)
	if err != nil {
		if !os.IsNotExist(err) {
			errs = append(errs, &FileError{dir, err})
		}
		return nil, paths, errs
	}
	for _, e := range ents {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".json") {
			continue
		}
		p := filepath.Join(dir, e.Name())
		t, err := LoadFile(p)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		themes = append(themes, t)
		paths[t.Name] = p
	}
	sort.SliceStable(themes, func(i, j int) bool { return themes[i].Name < themes[j].Name })
	return themes, paths, errs
}

// Active holds the theme in use. Replacing it never leaves it half-updated.
type Active struct{ cur *Theme }

// NewActive starts with the Bellu theme.
func NewActive() (*Active, error) {
	t, err := Bellu()
	if err != nil {
		return nil, err
	}
	return &Active{cur: t}, nil
}

// Theme returns the active theme.
func (a *Active) Theme() *Theme { return a.cur }

// Use loads a custom theme file and activates it. On failure the previous
// theme stays active and the error names the file.
func (a *Active) Use(path string) error {
	t, err := LoadFile(path)
	if err != nil {
		return err
	}
	a.cur = t
	return nil
}

// UseBellu activates the built-in theme.
func (a *Active) UseBellu() error {
	t, err := Bellu()
	if err != nil {
		return err
	}
	a.cur = t
	return nil
}
