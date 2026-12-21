package main

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/bskg"
	"github.com/dhana0123/bellu-code/internal/vulnsource"
)

// cveClientSel chooses the BSKG client of the CVE detail views from the active
// vulnerability source: the Own_Graph client when self_hosted, otherwise the
// hosted client (nil when Graph_Mode is not configured).
type cveClientSel struct {
	mu      sync.Mutex
	active  func(ctx context.Context) vulnsource.Active
	ownURL  func() string
	ownKey  func() string
	timeout time.Duration
	hosted  *bskg.Client
	set     func(*bskg.Client)
}

// bindResolver reads the active source and the Own_Graph credentials of r.
func (s *cveClientSel) bindResolver(r *vulnsource.Resolver) {
	s.mu.Lock()
	s.active, s.ownURL, s.ownKey = r.Active, r.GraphURL, r.GraphKey
	s.mu.Unlock()
	s.reapply()
}

// bindTarget sets the hosted client and the function that installs a client
// (cvesource.DB.SetBSKG), then applies the choice.
func (s *cveClientSel) bindTarget(hosted *bskg.Client, timeout time.Duration, set func(*bskg.Client)) {
	s.mu.Lock()
	s.hosted, s.timeout, s.set = hosted, timeout, set
	s.mu.Unlock()
	s.reapply()
}

// setHosted records a new hosted client (a key was set or removed) and
// re-applies the choice.
func (s *cveClientSel) setHosted(c *bskg.Client) {
	s.mu.Lock()
	s.hosted = c
	s.mu.Unlock()
	s.reapply()
}

// reapply recomputes the active source and installs the matching client.
// Safe on nil and before the target is bound.
func (s *cveClientSel) reapply() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.set == nil {
		return
	}
	s.set(s.pick())
}

func (s *cveClientSel) pick() *bskg.Client {
	if s.active != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if s.active(ctx).Kind == vulnsource.KindSelfHosted {
			var url, key string
			if s.ownURL != nil {
				url = s.ownURL()
			}
			if s.ownKey != nil {
				key = strings.TrimSpace(s.ownKey())
			}
			return bskg.New(bskg.Config{URL: url, Key: key, Timeout: s.timeout})
		}
	}
	return s.hosted
}

// applyCVEClient wires the selection into the findings wiring and the Own_Graph
// service. Safe on nil.
func (w *findingsWiring) applyCVEClient(res *vulnsource.Resolver, vs *vulnSetup) {
	if w == nil || res == nil {
		return
	}
	w.cveSel.bindResolver(res)
	if vs != nil {
		vs.onOwnGraph = w.cveSel.reapply
	}
}

// afterSourceChange runs next, then rebuilds the hosted client from the
// current Intel token and re-applies the CVE client. Use it for hooks fired
// after an Intel connect, token refresh, disconnect or revoke. Safe on nil.
func (w *findingsWiring) afterSourceChange(next func()) func() {
	return func() {
		if next != nil {
			next()
		}
		if w != nil {
			w.cveSel.setHosted(w.hostedClientNow())
		}
	}
}

// hostedClientNow returns the hosted client for the current Intel state, or
// nil when no builder is bound.
func (w *findingsWiring) hostedClientNow() *bskg.Client {
	if w == nil || w.hostedClient == nil {
		return nil
	}
	return w.hostedClient()
}

// ownGraphNotify calls vs.onOwnGraph after a successful Save or Remove.
type ownGraphNotify struct {
	*vulnsource.OwnGraph
	vs *vulnSetup // onOwnGraph is read per call; may be nil
}

func (o ownGraphNotify) changed() {
	if o.vs != nil && o.vs.onOwnGraph != nil {
		o.vs.onOwnGraph()
	}
}

func (o ownGraphNotify) Save(ctx context.Context, url, key string) (vulnsource.State, error) {
	st, err := o.OwnGraph.Save(ctx, url, key)
	if err == nil {
		o.changed()
	}
	return st, err
}

func (o ownGraphNotify) Remove(ctx context.Context) (vulnsource.State, error) {
	st, err := o.OwnGraph.Remove(ctx)
	if err == nil {
		o.changed()
	}
	return st, err
}
