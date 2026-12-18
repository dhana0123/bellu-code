// Package format runs code formatters on files the agent changes. This file
// holds the formatter type and Resolve, which turns the formatters config
// key and the built-in list into the list a project uses.
package format

import (
	"maps"
	"slices"

	"github.com/dhana0123/bellu-code/internal/core/config"
)

// FileToken in a command is replaced by the absolute path of the file.
const FileToken = "$FILE"

// Formatter is one formatter. A formatter from config has Command; a
// built-in has Detect, which returns the command when its tool (and its
// project marker, if it needs one) is found under root, or nil.
type Formatter struct {
	Name        string
	Command     []string          // argv; FileToken is replaced by the absolute path
	Extensions  []string          // ".go", ".ts"; matched case-sensitively
	Environment map[string]string // added to the server environment
	Detect      func(root string) []string
}

// Argv returns the command of f for the project at root, or nil when f is
// not available there.
func (f Formatter) Argv(root string) []string {
	if f.Command != nil {
		return slices.Clone(f.Command)
	}
	if f.Detect != nil {
		return f.Detect(root)
	}
	return nil
}

// Resolve returns the formatter list of a formatters setting: nil when the
// setting is unset or false; the built-ins when it is true; for an object,
// the built-ins with each entry applied in file order. An entry with Disabled
// removes the formatter of its name. An entry with a built-in's name
// replaces that built-in's command (when it gives one) and extensions (when
// it gives them) and adds its environment over the built-in's, keeping the
// built-in's place. Any other entry is added at the end; one without a
// command is skipped because there is nothing to run.
func Resolve(setting *config.Formatters, builtins []Formatter) []Formatter {
	if setting == nil || !setting.Enabled {
		return nil
	}
	list := slices.Clone(builtins)
	for _, e := range setting.Entries {
		i := slices.IndexFunc(list, func(f Formatter) bool { return f.Name == e.Name })
		if e.Disabled != nil && *e.Disabled {
			if i >= 0 {
				list = slices.Delete(list, i, i+1)
			}
			continue
		}
		if i < 0 {
			if len(e.Command) == 0 {
				continue
			}
			list = append(list, Formatter{
				Name:        e.Name,
				Command:     slices.Clone(e.Command),
				Extensions:  slices.Clone(e.Extensions),
				Environment: maps.Clone(e.Environment),
			})
			continue
		}
		f := list[i]
		if len(e.Command) > 0 {
			f.Command, f.Detect = slices.Clone(e.Command), nil
		}
		if e.Extensions != nil {
			f.Extensions = slices.Clone(e.Extensions)
		}
		if len(e.Environment) > 0 {
			env := maps.Clone(f.Environment)
			if env == nil {
				env = map[string]string{}
			}
			maps.Copy(env, e.Environment)
			f.Environment = env
		}
		list[i] = f
	}
	return list
}

// Available returns the formatters of list that can run in the project at
// root, in list order, each with its Command filled in and Detect cleared.
func Available(list []Formatter, root string) []Formatter {
	var out []Formatter
	for _, f := range list {
		argv := f.Argv(root)
		if len(argv) == 0 {
			continue
		}
		f.Command, f.Detect = argv, nil
		out = append(out, f)
	}
	return out
}
