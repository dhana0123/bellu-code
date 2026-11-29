package codescan

import (
	"encoding/json"
	"strconv"

	"github.com/bellu/bellucode/services/bellud/internal/scanners"

	"github.com/bellu/bellucode/services/bellud/internal/findings"
	"github.com/bellu/bellucode/services/bellud/internal/graph/batch"
	"github.com/bellu/bellucode/services/bellud/internal/graph/identity"
	"github.com/bellu/bellucode/services/bellud/internal/graph/schema/codeschema"
)

// graphCollector prefixes the batch Collector of every Graph_Linker batch.
const graphCollector = "codescan"

// FileEntityLookup reports whether a code_file entity exists for the
// repository-relative path, and returns its Entity_ID. A nil lookup means no
// code_file entity is known, so no relation to one is written (Requirement
// 11.2).
type FileEntityLookup func(relPath string) (entityID string, ok bool)

// findingState reads the verification state and evidence method from the
// finding's Details. The state defaults to unverified.
func findingState(f findings.Finding) (state, method string) {
	state = VerificationUnverified
	var d struct {
		State  string `json:"verification_state"`
		Method string `json:"evidence_method"`
	}
	if len(f.Details) > 0 && json.Unmarshal(f.Details, &d) == nil {
		if d.State != "" {
			state = d.State
		}
		method = d.Method
	}
	return state, method
}

// findingIdentity is the identity attribute set of a finding entity.
func findingIdentity(id string) map[string]string { return map[string]string{"id": id} }

// FindingEntityID returns the Entity_ID of the finding entity for a finding
// ID. It is stable across computations and processes (Requirement 11.14).
func FindingEntityID(findingID string) (string, error) {
	h, err := identity.Hash(codeschema.KindFinding, findingIdentity(findingID))
	return string(h), err
}

// LinkBatch builds the batch that writes one finding entity per finding, an
// affects relation to the repository (f.AssetID), and a relation to the
// flagged file's code_file entity only when lookup finds one. Attributes are
// limited to the set allowed by Requirement 11.8 and carry no source text.
//
// The batch Retain rule keeps finding entities of other jobs, so applying it
// does not retire them.
func LinkBatch(fs []findings.Finding, lookup FileEntityLookup) (batch.Batch, error) {
	b := batch.Batch{Collector: graphCollector + ":link"}
	b.Retain = []batch.Retain{{Kind: codeschema.KindFinding}}
	for _, f := range fs {
		eid, err := FindingEntityID(f.ID)
		if err != nil {
			return batch.Batch{}, err
		}
		state, method := findingState(f)
		attrs := map[string]any{
			"finding_id":         f.ID,
			"finding_type":       string(f.Type),
			"rule_id":            f.RuleID,
			"severity":           string(f.Severity),
			"category":           string(f.Category),
			"verification_state": state,
		}
		if method != "" {
			attrs["evidence_method"] = method
		}
		if len(f.Evidence) > 0 {
			ev := f.Evidence[0]
			attrs["file_path"] = ev.Ref
			attrs["start_line"] = strconv.Itoa(ev.Line)
		}
		b.Entities = append(b.Entities, batch.Entity{Type: codeschema.KindFinding, Identity: findingIdentity(f.ID), Attributes: attrs})
		if f.AssetID != "" {
			b.Relations = append(b.Relations, batch.Relation{Type: codeschema.RelAffects, From: eid, To: f.AssetID})
		}
		if lookup != nil && len(f.Evidence) > 0 {
			if fid, ok := lookup(f.Evidence[0].Ref); ok && fid != "" {
				b.Relations = append(b.Relations, batch.Relation{Type: codeschema.RelAffects, From: eid, To: fid})
			}
		}
	}
	return b, nil
}

// StateBatch builds the single-attribute update batch for a Verification_State
// change. It sets only verification_state, leaving other attributes and all
// relations unchanged (Requirement 11.9). It writes no relation, so an AI
// verdict never alters a relation's confidence (Requirement 11.10).
func StateBatch(findingID, state string) batch.Batch {
	return attrUpdate(findingID, map[string]any{"verification_state": state})
}

// ResolvedBatch builds the batch that marks a finding entity resolved while
// keeping the entity and its relations (Requirement 11.11).
func ResolvedBatch(findingID string) batch.Batch {
	return attrUpdate(findingID, map[string]any{"status": string(findings.StatusResolved)})
}

func attrUpdate(findingID string, attrs map[string]any) batch.Batch {
	return batch.Batch{
		Collector: graphCollector + ":update",
		Retain:    []batch.Retain{{Kind: codeschema.KindFinding}},
		Entities:  []batch.Entity{{Type: codeschema.KindFinding, Identity: findingIdentity(findingID), Attributes: attrs}},
	}
}

// MarkResolved is the scanners.FindingsSink OnResolved hook. It writes the
// resolved-mark batch for each finding that ResolveMissing resolved, for the
// code scanner only. A failed batch is ignored; the finding stays resolved in
// the store (Requirement 11.11).
func MarkResolved(_ scanners.Target, k scanners.Kind, ids []string, ingest func(batch.Batch) error) {
	if k != scanners.KindCode || ingest == nil {
		return
	}
	for _, id := range ids {
		_ = ingest(ResolvedBatch(id))
	}
}
