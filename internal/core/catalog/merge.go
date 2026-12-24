package catalog

import (
	"slices"
	"sort"

	"github.com/dhana0123/bellu-code/internal/core/config"
)

// Merge returns every model of base and every model declared in
// overrides. Where both define a model, each field set in the override replaces
// the catalog value. base is never modified and the result shares no memory
// with it. The result is sorted by provider id, then model id.
func Merge(base Snapshot, overrides map[string]config.Provider) []Model {
	var out []Model
	seen := map[string]bool{}
	for pid, p := range base {
		po := overrides[pid]
		for mid, m := range p.Models {
			seen[pid+"\x00"+mid] = true
			mo, ok := po.Models[mid]
			m = m.clone()
			m.ProviderID, m.ID = pid, mid
			if ok {
				applyOverride(&m, mo)
			}
			out = append(out, m)
		}
	}
	for pid, po := range overrides {
		for mid, mo := range po.Models {
			if seen[pid+"\x00"+mid] {
				continue
			}
			m := Model{ProviderID: pid, ID: mid, Name: mid}
			applyOverride(&m, mo)
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ProviderID != out[j].ProviderID {
			return out[i].ProviderID < out[j].ProviderID
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// MergeProviders returns every provider of base and every provider declared in
// overrides, sorted by id. A configured provider name replaces the catalog name.
func MergeProviders(base Snapshot, overrides map[string]config.Provider) []ProviderInfo {
	names := map[string]string{}
	for pid, p := range base {
		names[pid] = p.Name
	}
	for pid, po := range overrides {
		if po.Name != "" {
			names[pid] = po.Name
		} else if _, ok := names[pid]; !ok {
			names[pid] = pid
		}
	}
	out := make([]ProviderInfo, 0, len(names))
	for pid, n := range names {
		if n == "" {
			n = pid
		}
		out = append(out, ProviderInfo{ID: pid, Name: n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func applyOverride(m *Model, o config.ModelOverride) {
	if o.MaxTokensField != "" {
		m.MaxTokensField = o.MaxTokensField
	}
	if o.Name != "" {
		m.Name = o.Name
	}
	if o.Disabled != nil {
		m.Disabled = *o.Disabled
	}
	if l := o.Limit; l != nil {
		if l.Context != 0 {
			m.Limit.Context = l.Context
		}
		if l.Input != 0 {
			m.Limit.Input = l.Input
		}
		if l.Output != 0 {
			m.Limit.Output = l.Output
		}
	}
	if c := o.Cost; c != nil {
		if c.Input != nil {
			m.Cost.Input = *c.Input
		}
		if c.Output != nil {
			m.Cost.Output = *c.Output
		}
		if c.CacheRead != nil {
			m.Cost.CacheRead = *c.CacheRead
		}
		if c.CacheWrite != nil {
			m.Cost.CacheWrite = *c.CacheWrite
		}
	}
	if c := o.Capabilities; c != nil {
		if c.Tools != nil {
			m.Capabilities.Tools = *c.Tools
		}
		if c.Reasoning != nil {
			m.Capabilities.Reasoning = *c.Reasoning
		}
		if c.Temperature != nil {
			m.Capabilities.Temperature = *c.Temperature
		}
		if c.Input != nil {
			m.Capabilities.Input = slices.Clone(c.Input)
			m.Capabilities.Attachment = hasAttachmentInput(c.Input)
		}
		if c.Output != nil {
			m.Capabilities.Output = slices.Clone(c.Output)
		}
	}
}

// hasAttachmentInput reports whether any input modality is not plain text.
func hasAttachmentInput(in []string) bool {
	for _, s := range in {
		if s != "text" {
			return true
		}
	}
	return false
}
