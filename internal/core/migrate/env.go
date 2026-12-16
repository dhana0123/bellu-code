package migrate

import (
	"fmt"
	"sort"

	"github.com/dhana0123/bellu-code/internal/core/migrate/legacynames"
)

// legacyPriority orders legacy names that map to the same Bellu name. When
// several of them are set and the Bellu name is not, the first one in this list
// wins and the others are reported as ignored. Names not listed rank after the
// listed ones, in sorted order, so the result never depends on map iteration.
//
// The only collision in the current table is BELLU_PASSWORD, fed by
// the legacy SERVER_PASSWORD and PASSWORD names. The "SERVER_" name wins
// because it is the more specific one.
var legacyPriority = []string{
	legacynames.EnvPrefix + "SERVER_PASSWORD",
	legacynames.EnvPrefix + "PASSWORD",
}

// EnvOverlay is the result of applying the legacy variable names to one
// environment. It never touches the process environment.
type EnvOverlay struct {
	// Values holds the Bellu name -> value pairs that come from a legacy name.
	// Bellu variables that are already set are not repeated here.
	Values map[string]string
	// Warnings are the messages to log, in a stable order, one per legacy name.
	Warnings []string
}

// Get returns the overlay value of a Bellu variable name.
func (o EnvOverlay) Get(name string) (string, bool) {
	v, ok := o.Values[name]
	return v, ok
}

// Wrap returns a getenv that answers from the overlay first and from getenv
// otherwise. A non-empty Bellu value is never in the overlay, so it still wins.
func (o EnvOverlay) Wrap(getenv func(string) string) func(string) string {
	return func(name string) string {
		if v, ok := o.Values[name]; ok {
			return v
		}
		return getenv(name)
	}
}

// BuildEnvOverlay applies the per-name legacy table to the variables that
// getenv exposes. Empty values count as unset.
//
//   - A non-empty Bellu variable wins. Each set legacy name that maps to it is
//     ignored and warned about.
//   - Otherwise the highest-priority non-empty legacy name supplies the value,
//     with one deprecation warning naming both names. Any other set legacy name
//     for the same Bellu variable is ignored and warned about.
func BuildEnvOverlay(getenv func(string) string) EnvOverlay {
	out := EnvOverlay{Values: map[string]string{}}
	byTarget := map[string][]string{}
	for legacy, bellu := range legacynames.EnvNames() {
		byTarget[bellu] = append(byTarget[bellu], legacy)
	}
	targets := make([]string, 0, len(byTarget))
	for t := range byTarget {
		targets = append(targets, t)
		sortLegacy(byTarget[t])
	}
	sort.Strings(targets)

	for _, bellu := range targets {
		var set []string
		for _, legacy := range byTarget[bellu] {
			if getenv(legacy) != "" {
				set = append(set, legacy)
			}
		}
		if len(set) == 0 {
			continue
		}
		rest := set
		if getenv(bellu) == "" {
			winner := set[0]
			out.Values[bellu] = getenv(winner)
			out.Warnings = append(out.Warnings, fmt.Sprintf(
				"environment variable %s is deprecated; use %s instead (applying the value of %s)", winner, bellu, winner))
			rest = set[1:]
		}
		for _, legacy := range rest {
			out.Warnings = append(out.Warnings, fmt.Sprintf(
				"environment variable %s is ignored because it is superseded; %s is used", legacy, winningName(bellu, set, getenv)))
		}
	}
	return out
}

func winningName(bellu string, set []string, getenv func(string) string) string {
	if getenv(bellu) != "" {
		return bellu
	}
	return set[0]
}

func sortLegacy(names []string) {
	rank := func(n string) int {
		for i, p := range legacyPriority {
			if p == n {
				return i
			}
		}
		return len(legacyPriority)
	}
	sort.Slice(names, func(i, j int) bool {
		ri, rj := rank(names[i]), rank(names[j])
		if ri != rj {
			return ri < rj
		}
		return names[i] < names[j]
	})
}
