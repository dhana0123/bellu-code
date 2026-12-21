package catalog

import (
	"encoding/json"
	"errors"
	"slices"
)

// The models.dev catalog (api.json) has no "providers" wrapper: each top-level
// key is a provider id, and a model states its capabilities as flat flags.
type devModel struct {
	Name        string `json:"name"`
	Status      string `json:"status"`
	Attachment  bool   `json:"attachment"`
	Reasoning   bool   `json:"reasoning"`
	ToolCall    bool   `json:"tool_call"`
	Temperature bool   `json:"temperature"`
	ReleaseDate string `json:"release_date"`
	Modalities  struct {
		Input  []string `json:"input"`
		Output []string `json:"output"`
	} `json:"modalities"`
	Limit Limit `json:"limit"`
	Cost  Cost  `json:"cost"`
}

type devProvider struct {
	Name   string                     `json:"name"`
	Models map[string]json.RawMessage `json:"models"`
}

// parseModelsDev decodes the models.dev layout. Models that models.dev marks
// deprecated are left out, and so are models that are not for chat: those with
// no context or output limit, or whose output has no text (image and video
// generators). Like Parse, it skips what does not decode and fails
// when nothing usable is left.
func parseModelsDev(top map[string]json.RawMessage) (Snapshot, error) {
	snap := Snapshot{}
	n := 0
	for pid, raw := range top {
		var dp devProvider
		if pid == "" || json.Unmarshal(raw, &dp) != nil || len(dp.Models) == 0 {
			continue
		}
		p := SnapshotProvider{Name: dp.Name, Models: map[string]Model{}}
		for mid, mraw := range dp.Models {
			var dm devModel
			if mid == "" || json.Unmarshal(mraw, &dm) != nil || dm.Status == "deprecated" || !chatModel(dm) {
				continue
			}
			wm := wireModel{
				Name: dm.Name, Limit: dm.Limit, Cost: dm.Cost, ReleaseDate: dm.ReleaseDate,
				Capabilities: Capabilities{
					Tools: dm.ToolCall, Reasoning: dm.Reasoning, Attachment: dm.Attachment, Temperature: dm.Temperature,
					Input: dm.Modalities.Input, Output: dm.Modalities.Output,
				},
			}
			if !valid(wm) {
				continue
			}
			if wm.Name == "" {
				wm.Name = mid
			}
			if !wm.Capabilities.Attachment && hasAttachmentInput(wm.Capabilities.Input) {
				wm.Capabilities.Attachment = true
			}
			p.Models[mid] = Model{
				ProviderID: pid, ID: mid, Name: wm.Name, Limit: wm.Limit,
				Cost: wm.Cost, Capabilities: wm.Capabilities, ReleaseDate: wm.ReleaseDate,
			}
			n++
		}
		if len(p.Models) > 0 {
			snap[pid] = p
		}
	}
	if n == 0 {
		return nil, errors.New("catalog has no usable models")
	}
	return snap, nil
}

// chatModel reports whether m can serve a chat turn.
func chatModel(m devModel) bool {
	if m.Limit.Context <= 0 || m.Limit.Output <= 0 {
		return false
	}
	return len(m.Modalities.Output) == 0 || slices.Contains(m.Modalities.Output, "text")
}
