// Package vulnsource decides which vulnerability source a lookup uses
// (basic OSV, hosted Bellu Graph, or an own self-hosted graph).
package vulnsource

import (
	"context"
	"strings"
)

// Kind identifies a vulnerability source.
type Kind string

const (
	KindBasic      Kind = "basic"
	KindHosted     Kind = "hosted"
	KindSelfHosted Kind = "self_hosted"
)

// Label is the user-facing name of the source.
func (k Kind) Label() string {
	switch k {
	case KindHosted:
		return "Full · Hosted"
	case KindSelfHosted:
		return "Full · Self-hosted"
	default:
		return "Basic · OSV"
	}
}

// Inputs are the facts the source choice depends on. They are read fresh on
// every resolution.
type Inputs struct {
	IntelValid bool   // Intel sign-in state is connected
	GraphURL   string // vuln.graph_url
	GraphKey   bool   // vault entry vuln/own_graph_key present and non-empty
}

// Resolve picks the source: a valid Intel sign-in wins, then a complete own
// graph (URL and key), otherwise basic.
func Resolve(in Inputs) Kind {
	if in.IntelValid {
		return KindHosted
	}
	if strings.TrimSpace(in.GraphURL) != "" && in.GraphKey {
		return KindSelfHosted
	}
	return KindBasic
}

// Active is the resolved source with its label.
type Active struct {
	Kind  Kind   `json:"kind"`
	Label string `json:"label"`
}

// Package is one package to look up.
type Package struct {
	Ecosystem, Name, Version, Purl string
}

// EngineParams configure the Rust vuln engine for hosted and self-hosted
// sources. The engine never falls back to OSV for these sources.
type EngineParams struct {
	BSKGURL       string
	Key           func() string
	NoOSVFallback bool // always true
	CacheKey      string
}

// Plan describes what a scan run does for the active source.
type Plan struct {
	Kind    Kind
	Engine  *EngineParams // hosted and self_hosted
	Checker *Checker      // basic only
}

// VulnSource is one vulnerability source.
type VulnSource interface {
	Kind() Kind
	Plan(ctx context.Context) (Plan, error)
}

type basicSource struct{ checker *Checker }

func (basicSource) Kind() Kind { return KindBasic }
func (s basicSource) Plan(context.Context) (Plan, error) {
	return Plan{Kind: KindBasic, Checker: s.checker}, nil
}

// graphSource serves both full sources; they differ in kind and credentials.
type graphSource struct {
	kind Kind
	url  func() string
	key  func() string
}

func (s graphSource) Kind() Kind { return s.kind }
func (s graphSource) Plan(context.Context) (Plan, error) {
	return Plan{Kind: s.kind, Engine: &EngineParams{
		BSKGURL:       s.url(),
		Key:           s.key,
		NoOSVFallback: true,
		CacheKey:      string(s.kind),
	}}, nil
}

type hostedSource struct{ graphSource }
type selfHostedSource struct{ graphSource }

// Resolver resolves the active source from injected readers. Every call reads
// them again, so changes apply to later lookups without a restart.
type Resolver struct {
	IntelValid func() bool   // Intel connected
	GraphURL   func() string // vuln.graph_url
	GraphKey   func() string // vault vuln/own_graph_key
	HostedURL  func() string // cve.bskg_url
	HostedKey  func() string // cve/bskg_api_key
	Checker    *Checker      // used by the basic source
}

func str(f func() string) string {
	if f == nil {
		return ""
	}
	return f()
}

func (r *Resolver) inputs() Inputs {
	return Inputs{
		IntelValid: r.IntelValid != nil && r.IntelValid(),
		GraphURL:   str(r.GraphURL),
		GraphKey:   strings.TrimSpace(str(r.GraphKey)) != "",
	}
}

func orEmpty(f func() string) func() string {
	return func() string { return str(f) }
}

// Source returns the VulnSource for the current inputs.
func (r *Resolver) Source() VulnSource {
	switch Resolve(r.inputs()) {
	case KindHosted:
		return hostedSource{graphSource{KindHosted, orEmpty(r.HostedURL), orEmpty(r.HostedKey)}}
	case KindSelfHosted:
		return selfHostedSource{graphSource{KindSelfHosted, orEmpty(r.GraphURL), orEmpty(r.GraphKey)}}
	default:
		return basicSource{r.Checker}
	}
}

// Active returns the current source kind and label.
func (r *Resolver) Active(ctx context.Context) Active {
	k := Resolve(r.inputs())
	return Active{Kind: k, Label: k.Label()}
}

// Plan returns the plan of the current source.
func (r *Resolver) Plan(ctx context.Context) (Plan, error) {
	return r.Source().Plan(ctx)
}
