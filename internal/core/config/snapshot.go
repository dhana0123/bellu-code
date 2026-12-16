package config

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync/atomic"
)

// Snapshot holds the current resolved config. Readers call Current without
// locking; a reload swaps the whole value with Store.
type Snapshot struct {
	p atomic.Pointer[Resolved]
}

// NewSnapshot returns a snapshot holding r.
func NewSnapshot(r *Resolved) *Snapshot {
	s := &Snapshot{}
	s.p.Store(r)
	return s
}

// Current returns the resolved config. It is never nil: an empty snapshot
// answers with the defaults.
func (s *Snapshot) Current() *Resolved {
	if r := s.p.Load(); r != nil {
		return r
	}
	return &Resolved{Config: Default(), Sources: []string{"defaults"}}
}

// Store swaps in r.
func (s *Snapshot) Store(r *Resolved) { s.p.Store(r) }

// Startup loads the config for the first time. When any source fails it
// writes every error, one per line, to stderr and returns the error without a
// snapshot, so the caller exits before it listens.
func Startup(opts Options, stderr io.Writer) (*Snapshot, error) {
	res, err := Load(opts)
	if err != nil {
		reportStartupError(stderr, err)
		return nil, err
	}
	return NewSnapshot(res), nil
}

// MustStartup is Startup that exits the process with status 1 on bad config.
func MustStartup(opts Options) *Snapshot {
	return startupOrExit(opts, os.Stderr, os.Exit)
}

func startupOrExit(opts Options, stderr io.Writer, exit func(int)) *Snapshot {
	s, err := Startup(opts, stderr)
	if err != nil {
		exit(1)
		return nil
	}
	return s
}

func reportStartupError(w io.Writer, err error) {
	// Load joins one error per fault; each prints on its own line.
	for _, line := range strings.Split(err.Error(), "\n") {
		if line != "" {
			fmt.Fprintf(w, "bellu: invalid configuration: %s\n", line)
		}
	}
}
