package belluscan

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/bellu/bellucode/services/bellud/internal/bom"
	"github.com/bellu/bellucode/services/bellud/internal/canonical"
	"github.com/bellu/bellucode/services/bellud/internal/findings"
	"github.com/bellu/bellucode/services/bellud/internal/graph/batch"
	"github.com/bellu/bellucode/services/bellud/internal/graph/identity"
	"github.com/bellu/bellucode/services/bellud/internal/graph/schema/aischema"
	"github.com/bellu/bellucode/services/bellud/internal/graph/schema/codeschema"
	"github.com/bellu/bellucode/services/bellud/internal/scanners"
)

const (
	// pkgConnection and pkgCollectorPrefix equal the legacy Syft adapter's
	// values, so package entities keep their identity when the legacy adapter
	// is retired (Req 38.4) and the two never write twin entities.
	pkgConnection      = "syft"
	pkgCollectorPrefix = "syft:"
	// aiConnection equals the legacy aiinv adapter's value for the same reason.
	aiConnection = "aiinv"
	aiCollector  = "aiinv:"
	// linkCollector prefixes the finding link batches of Kind code.
	linkCollector = "codescan"
)

func assetName(t scanners.Target) string {
	if t.ID != "" {
		return t.ID
	}
	return t.Path
}

// purlType returns the type of a purl such as pkg:npm/x@1 -> npm.
func purlType(purl string) string {
	rest, ok := strings.CutPrefix(purl, "pkg:")
	if !ok {
		return ""
	}
	typ, _, _ := strings.Cut(rest, "/")
	return strings.ToLower(typ)
}

// SBOM converts the packages of the report to the stored SBOM form.
func SBOM(t scanners.Target, pkgs []Package) bom.SBOM {
	out := bom.SBOM{Subject: assetName(t)}
	for _, p := range pkgs {
		bp := bom.Package{Name: p.Name, Ecosystem: purlType(p.Purl), Licenses: p.Licenses}
		if p.Version != "" {
			v := p.Version
			bp.Version = &v
		}
		if p.Purl != "" {
			u := p.Purl
			bp.Purl = &u
		}
		if p.SourceFile != "" {
			bp.Locations = []string{p.SourceFile}
		}
		if p.Relationship != "" {
			bp.Properties = map[string]string{"bellu-scan:relationship": p.Relationship}
		}
		out.Packages = append(out.Packages, bp)
	}
	return out
}

// PackageBatch builds the graph batch of the SBOM slice: one package entity
// per distinct purl and one declares_dependency relation per package from the
// repository. The collector is "syft:<asset>", so applying it replaces only
// this asset's packages.
func PackageBatch(t scanners.Target, pkgs []Package) (batch.Batch, error) {
	repoID := map[string]string{"path": t.Path}
	repoHash, err := identity.Hash("repository", repoID)
	if err != nil {
		return batch.Batch{}, fmt.Errorf("asset identity: %w", err)
	}
	out := batch.Batch{Collector: pkgCollectorPrefix + assetName(t)}
	out.Entities = append(out.Entities, batch.Entity{Type: "repository", Identity: repoID, Attributes: map[string]any{"source": Scanner}})
	seen := map[string]bool{}
	for _, p := range pkgs {
		if p.Purl == "" || seen[p.Purl] {
			continue
		}
		seen[p.Purl] = true
		id := map[string]string{"connection": pkgConnection, "scope": assetName(t), "purl": p.Purl}
		h, err := identity.Hash("package", id)
		if err != nil {
			return batch.Batch{}, fmt.Errorf("package %q identity: %w", p.Name, err)
		}
		attrs := map[string]any{"source": Scanner, "name": p.Name}
		if e := purlType(p.Purl); e != "" {
			attrs["ecosystem"] = e
		}
		if p.Version != "" {
			attrs["version"] = p.Version
		}
		if k, ok := canonical.Key(canonical.KindPurl, p.Purl); ok {
			attrs[canonical.AttrCanonicalKey] = k
		}
		out.Entities = append(out.Entities, batch.Entity{Type: "package", Identity: id, Attributes: attrs})
		out.Relations = append(out.Relations, batch.Relation{Type: "declares_dependency", From: string(repoHash), To: string(h)})
	}
	return out, nil
}

// aiItemID is the derived id of an inventory item: sha256(repo, path, name)[:16].
func aiItemID(repo, path, name string) string {
	sum := sha256.Sum256([]byte(repo + "\x00" + path + "\x00" + name))
	return hex.EncodeToString(sum[:16])
}

type aiDetails struct {
	Provider   string `json:"provider"`
	ModelOrSDK string `json:"model_or_sdk"`
}

// InventoryBatch builds the graph batch of Kind ai_inventory: one ai_service
// entity per (file, model or SDK) with ai_runs_in to the repository. The
// report's inventory entries name a provider and an SDK or model, which the
// legacy signature kinds (agent, tool, model) do not distinguish, so they all
// become ai_service entities.
func InventoryBatch(t scanners.Target, s Slice) (batch.Batch, error) {
	repoID := map[string]string{"path": t.Path}
	repoHash, err := identity.Hash("repository", repoID)
	if err != nil {
		return batch.Batch{}, fmt.Errorf("repository identity: %w", err)
	}
	out := batch.Batch{Collector: aiCollector + assetName(t)}
	out.Entities = append(out.Entities, batch.Entity{Type: "repository", Identity: repoID, Attributes: map[string]any{"source": Scanner}})
	seen := map[string]bool{}
	for _, f := range s.Findings {
		var d aiDetails
		if err := json.Unmarshal(f.Details, &d); err != nil || d.ModelOrSDK == "" {
			continue
		}
		id := aiItemID(assetName(t), f.File, d.ModelOrSDK)
		if seen[id] {
			continue
		}
		seen[id] = true
		idm := map[string]string{"connection": aiConnection, "id": id}
		h, err := identity.Hash(aischema.KindService, idm)
		if err != nil {
			return batch.Batch{}, fmt.Errorf("ai item %q identity: %w", d.ModelOrSDK, err)
		}
		out.Entities = append(out.Entities, batch.Entity{Type: aischema.KindService, Identity: idm, Attributes: map[string]any{
			"source": Scanner, "repo": assetName(t), "path": rtext(f.File), "name": rtext(d.ModelOrSDK),
			"provider": rtext(d.Provider), "file": rtext(f.File), "line": f.StartLine,
		}})
		out.Relations = append(out.Relations, batch.Relation{Type: aischema.RelRunsIn, From: string(h), To: string(repoHash)})
	}
	return out, nil
}

// FindingEntityID returns the Entity_ID of the finding entity of a finding ID.
func FindingEntityID(findingID string) (string, error) {
	h, err := identity.Hash(codeschema.KindFinding, map[string]string{"id": findingID})
	return string(h), err
}

// LinkBatch builds the batch that writes one finding entity per code finding
// and an affects relation to the repository. It carries no source text.
func LinkBatch(fs []findings.Finding) (batch.Batch, error) {
	b := batch.Batch{Collector: linkCollector + ":link", Retain: []batch.Retain{{Kind: codeschema.KindFinding}}}
	for _, f := range fs {
		eid, err := FindingEntityID(f.ID)
		if err != nil {
			return batch.Batch{}, err
		}
		attrs := map[string]any{
			"finding_id": f.ID, "finding_type": string(f.Type), "rule_id": f.RuleID,
			"severity": string(f.Severity), "category": string(f.Category), "verification_state": "unverified",
		}
		if len(f.Evidence) > 0 {
			ev := f.Evidence[len(f.Evidence)-1]
			attrs["file_path"] = ev.Ref
			attrs["start_line"] = strconv.Itoa(ev.Line)
		}
		b.Entities = append(b.Entities, batch.Entity{Type: codeschema.KindFinding, Identity: map[string]string{"id": f.ID}, Attributes: attrs})
		if f.AssetID != "" {
			b.Relations = append(b.Relations, batch.Relation{Type: codeschema.RelAffects, From: eid, To: f.AssetID})
		}
	}
	return b, nil
}

// MarkResolved is the scanners.FindingsSink OnResolved hook for Kind code: it
// marks each resolved finding entity resolved and keeps its relations. A failed
// batch is ignored; the finding stays resolved in the store.
func MarkResolved(_ scanners.Target, k scanners.Kind, ids []string, ingest func(batch.Batch) error) {
	if k != scanners.KindCode || ingest == nil {
		return
	}
	for _, id := range ids {
		_ = ingest(batch.Batch{
			Collector: linkCollector + ":update",
			Retain:    []batch.Retain{{Kind: codeschema.KindFinding}},
			Entities: []batch.Entity{{Type: codeschema.KindFinding, Identity: map[string]string{"id": id},
				Attributes: map[string]any{"status": string(findings.StatusResolved)}}},
		})
	}
}
