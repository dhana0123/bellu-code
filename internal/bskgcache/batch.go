package bskgcache

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/bskg"
	"github.com/dhana0123/bellu-code/internal/bskgschema"
	"github.com/dhana0123/bellu-code/internal/graph/batch"
	"github.com/dhana0123/bellu-code/internal/graph/identity"
)

var (
	errBadBody = errors.New("bad_response")
	errApply   = errors.New("graph_apply_failed")
)

// CollectorName returns the collector name of the batch for purl.
func CollectorName(purl string) string { return "bskg/" + purl }

// vuln is one vulnerability or advisory BSKG reports for a package.
type vuln struct {
	ID       string
	Severity string
	Summary  string
}

func (v vuln) kind() string {
	if strings.HasPrefix(strings.ToUpper(v.ID), "CVE-") {
		return bskgschema.KindCVE
	}
	return bskgschema.KindAdvisory
}

// parseVulns reads the vulnerability list of a package response. The list is
// under "vulnerabilities" or "items"; an entry names itself by "cveID" or "id".
func parseVulns(body []byte) ([]vuln, error) {
	var env struct {
		Vulnerabilities []json.RawMessage `json:"vulnerabilities"`
		Items           []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, errBadBody
	}
	raw := env.Vulnerabilities
	if raw == nil {
		raw = env.Items
	}
	seen := map[string]bool{}
	var out []vuln
	for _, r := range raw {
		var f struct {
			CVEID       string `json:"cveID"`
			ID          string `json:"id"`
			Severity    string `json:"severity"`
			Summary     string `json:"summary"`
			Description string `json:"description"`
		}
		if json.Unmarshal(r, &f) != nil {
			return nil, errBadBody
		}
		id := strings.TrimSpace(f.CVEID)
		if id == "" {
			id = strings.TrimSpace(f.ID)
		}
		if id == "" {
			return nil, errBadBody
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		sum := f.Summary
		if sum == "" {
			sum = f.Description
		}
		if len(sum) > 512 {
			sum = sum[:512]
		}
		out = append(out, vuln{ID: id, Severity: strings.ToLower(f.Severity), Summary: sum})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// buildBatch makes the single Observation_Batch of one package: the lookup
// entity (also written for zero results), the cve/advisory entities and the
// has_vulnerability and looked_up relations from every entity carrying the purl.
func buildBatch(it *item, vulns []vuln, at time.Time) (batch.Batch, error) {
	stamp := at.UTC().Format(time.RFC3339Nano)
	b := batch.Batch{Collector: CollectorName(it.purl), ObservedAt: at}
	lookupID, err := hash(bskgschema.KindLookup, map[string]string{"purl": it.purl})
	if err != nil {
		return b, err
	}
	b.Entities = append(b.Entities, batch.Entity{
		Type: bskgschema.KindLookup, Identity: map[string]string{"purl": it.purl},
		Attributes: map[string]any{"purl": it.purl, "fetched_at": stamp, "count": len(vulns), "status": "ok"},
	})
	ids := it.ids()
	relAttrs := func() map[string]any {
		return map[string]any{"evidence": "source=bskg", "confidence": "extracted", "observed_at": stamp}
	}
	for _, from := range ids {
		b.Relations = append(b.Relations, batch.Relation{Type: bskgschema.RelLookedUp, From: from, To: lookupID, Attributes: relAttrs()})
	}
	for _, v := range vulns {
		id := map[string]string{"id": v.ID}
		to, err := hash(v.kind(), id)
		if err != nil {
			return b, err
		}
		b.Entities = append(b.Entities, batch.Entity{
			Type: v.kind(), Identity: id,
			Attributes: map[string]any{"id": v.ID, "source": "bskg", "fetched_at": stamp, "severity": v.Severity, "summary": v.Summary},
		})
		for _, from := range ids {
			b.Relations = append(b.Relations, batch.Relation{Type: bskgschema.RelHasVulnerability, From: from, To: to, Attributes: relAttrs()})
		}
	}
	return b, nil
}

func hash(kind string, attrs map[string]string) (string, error) {
	h, err := identity.Hash(kind, attrs)
	return string(h), err
}

// causeOf maps an error to a short label that carries no URL, key or body.
func causeOf(err error) string {
	if c := bskg.Cause(err); c != "" {
		return c
	}
	switch {
	case errors.Is(err, errBadBody), errors.Is(err, errApply):
		return err.Error()
	}
	var v *bskg.ValidationError
	if errors.As(err, &v) {
		return "invalid_purl"
	}
	return "unreachable"
}
