package main

import (
	"context"
	"database/sql"
	"strings"
	"time"

	coreconfig "github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/intellogin"
	"github.com/dhana0123/bellu-code/internal/vulnsource"
	"github.com/dhana0123/bellu-code/internal/vulnsource/osv"
)

// currentVulnPlan is Options.VulnPlan of the bellu-scan Coordinator. It reads
// the plan set by setVulnPlan on every run; before that it returns the zero
// Plan, which keeps the static Options.
func (w *findingsWiring) currentVulnPlan(ctx context.Context) vulnsource.Plan {
	if w == nil {
		return vulnsource.Plan{}
	}
	w.mu.Lock()
	f := w.vulnPlan
	w.mu.Unlock()
	if f == nil {
		return vulnsource.Plan{}
	}
	return f(ctx)
}

// setVulnPlan installs the plan reader. Safe on nil.
func (w *findingsWiring) setVulnPlan(f func(ctx context.Context) vulnsource.Plan) {
	if w == nil {
		return
	}
	w.mu.Lock()
	w.vulnPlan = f
	w.mu.Unlock()
}

// vulnResolverDeps are the live inputs of the source choice.
type vulnResolverDeps struct {
	Intel interface {
		Status(context.Context) (intellogin.Status, error)
	} // nil: never connected
	Creds   *credential.Store
	DB      *sql.DB
	Current func() coreconfig.Config
	// Hosted* default to the cve settings and the BSKG key manager of w.
	HostedURL func() string
	HostedKey func() string
	Version   string
}

// newVulnResolver builds the Resolver from existing pieces. Every reader is
// evaluated per call, so source changes apply to the next scan.
func newVulnResolver(d vulnResolverDeps) *vulnsource.Resolver {
	vuln := func() coreconfig.Vuln {
		if d.Current != nil {
			if v := d.Current().Vuln; v != nil {
				return *v
			}
		}
		return coreconfig.Vuln{}
	}
	ownKey := func() string {
		if d.Creds == nil {
			return ""
		}
		c, ok, err := d.Creds.Get(vulnsource.OwnGraphKeyEntry)
		if err != nil || !ok {
			return ""
		}
		return strings.TrimSpace(c.Key.Reveal())
	}
	var checker *vulnsource.Checker
	if d.DB != nil {
		checker = vulnsource.NewChecker(vulnsource.CheckerDeps{
			OSV:   osv.New(osv.Options{Version: d.Version}),
			Cache: vulnsource.NewCache(d.DB),
			Online: func() bool {
				o := vuln().OnlineLookups
				return o == nil || *o
			},
		})
	}
	return &vulnsource.Resolver{
		IntelValid: func() bool {
			if d.Intel == nil {
				return false
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			st, err := d.Intel.Status(ctx)
			return err == nil && st.Connected
		},
		GraphURL:  func() string { return vuln().GraphURL },
		GraphKey:  ownKey,
		HostedURL: d.HostedURL,
		HostedKey: d.HostedKey,
		Checker:   checker,
	}
}

// planFunc adapts Resolver.Plan to Options.VulnPlan. A failed plan falls back
// to basic, which sends nothing to a graph.
func planFunc(r *vulnsource.Resolver) func(context.Context) vulnsource.Plan {
	return func(ctx context.Context) vulnsource.Plan {
		pl, err := r.Plan(ctx)
		if err != nil {
			return vulnsource.Plan{Kind: vulnsource.KindBasic, Checker: r.Checker}
		}
		return pl
	}
}
