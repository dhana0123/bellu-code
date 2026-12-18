package config

import (
	"errors"
	"os"
	"path/filepath"
)

// Options tell Load where to look.
type Options struct {
	// Project is the project directory. Empty skips the project layers.
	Project string
	// Home is the user's home directory. Empty uses os.UserHomeDir.
	Home string
	// Getenv reads environment variables. Nil uses os.Getenv.
	Getenv func(string) string
	// Extra returns layers merged right after the defaults, below every
	// file and variable (the config of running plugins). Nil adds none.
	Extra func() []Layer
}

// Resolved is the result of merging every source.
type Resolved struct {
	Config Config
	// Sources lists the layers that took part, lowest precedence first.
	Sources []string

	getenv func(string) string
}

// Getenv answers the mapped BELLU_* names from the resolved Bellu_Config, so
// copied code that reads variables sees file values and env values through one
// precedence rule. Other names fall back to the process environment.
func (r *Resolved) Getenv(name string) string {
	if v := r.lookup(name); v != "" {
		return v
	}
	if r.getenv != nil {
		return r.getenv(name)
	}
	return os.Getenv(name)
}

// GlobalDir is the global config folder, ~/.config/bellu.
func GlobalDir(home string) string { return filepath.Join(home, ".config", "bellu") }

// fileNames are tried in order, so bellu.jsonc wins over bellu.json.
var fileNames = []string{"bellu.json", "bellu.jsonc"}

// FilePaths returns the config files that Load reads, lowest precedence first:
// global, project root, then <project>/.bellu.
func FilePaths(opts Options) []string {
	home := opts.Home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	var dirs []string
	if home != "" {
		dirs = append(dirs, GlobalDir(home))
	}
	if opts.Project != "" {
		dirs = append(dirs, opts.Project, filepath.Join(opts.Project, ".bellu"))
	}
	var out []string
	for _, d := range dirs {
		for _, n := range fileNames {
			out = append(out, filepath.Join(d, n))
		}
	}
	return out
}

// Load merges, lowest to highest: defaults, extra layers (plugins), global
// files, project files, BELLU_* variables, BELLU_CONFIG_CONTENT. Missing files are skipped. Every
// problem found is returned in the error, which wraps *ParseError values (see
// ParseErrors); the Resolved value then holds the layers that did parse.
func Load(opts Options) (*Resolved, error) {
	getenv := opts.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	getenv = applyLegacyEnv(getenv)
	res := &Resolved{Config: Default(), Sources: []string{"defaults"}, getenv: getenv}
	if opts.Extra != nil {
		for _, l := range opts.Extra() {
			Merge(&res.Config, l.Config)
			res.Sources = append(res.Sources, l.Source)
		}
	}
	var errs []error

	for _, p := range FilePaths(opts) {
		layer, ok, err := ReadFile(p)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if ok {
			Merge(&res.Config, layer.Config)
			res.Sources = append(res.Sources, p)
		}
	}

	env, envErrs := envLayer(getenv)
	errs = append(errs, envErrs...)
	Merge(&res.Config, env.Config)
	res.Sources = append(res.Sources, env.Source)

	if content := getenv(EnvConfigContent); content != "" {
		layer, err := Parse(EnvConfigContent, []byte(content))
		if err != nil {
			errs = append(errs, err)
		} else {
			Merge(&res.Config, layer.Config)
			res.Sources = append(res.Sources, EnvConfigContent)
		}
	}
	return res, errors.Join(errs...)
}

// ParseErrors extracts every *ParseError from an error returned by Load.
func ParseErrors(err error) []*ParseError {
	if err == nil {
		return nil
	}
	var out []*ParseError
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		for _, e := range j.Unwrap() {
			out = append(out, ParseErrors(e)...)
		}
		return out
	}
	var pe *ParseError
	if errors.As(err, &pe) {
		out = append(out, pe)
	}
	return out
}
