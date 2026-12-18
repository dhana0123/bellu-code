package modelpick

import (
	"sort"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/catalog"
)

// smallFamilies are the cheap model families used for small tasks such as
// session titles, in order of preference. A model belongs to a family when
// its lower-case id matches.
var smallFamilies = []func(id string) bool{
	// OpenAI small family: gpt-*-mini, gpt-*-nano.
	func(id string) bool {
		return strings.HasPrefix(id, "gpt") && (strings.Contains(id, "mini") || strings.Contains(id, "nano"))
	},
	// Gemini Flash Lite.
	func(id string) bool { return strings.Contains(id, "gemini") && strings.Contains(id, "flash-lite") },
	// Gemini Flash.
	func(id string) bool {
		return strings.Contains(id, "gemini") && strings.Contains(id, "flash") && !strings.Contains(id, "lite")
	},
	// Claude Haiku.
	func(id string) bool { return strings.Contains(id, "haiku") },
}

// SmallModel returns the model used for small tasks of a session whose
// model is primary ("provider/model"): config small_model when it is
// available, else the first enabled text model of primary's provider in a
// small family (newest release first within a family). It returns "" when
// neither exists, so the caller uses primary.
func (r *Resolver) SmallModel(primary string) string {
	cfg := r.cfg()
	models := r.models(cfg)
	if pid, mid, ok := SplitRef(cfg.SmallModel); ok {
		if _, ok := r.available(models, pid, mid); ok {
			return pid + "/" + mid
		}
	}
	pid, _, ok := SplitRef(primary)
	if !ok || !r.Usable(pid) {
		return ""
	}
	var cands []catalog.Model
	for _, m := range models {
		if m.ProviderID == pid && !m.Disabled && textModel(m) {
			cands = append(cands, m)
		}
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].ReleaseDate != cands[j].ReleaseDate {
			return cands[i].ReleaseDate > cands[j].ReleaseDate
		}
		return cands[i].ID < cands[j].ID
	})
	for _, in := range smallFamilies {
		for _, m := range cands {
			if in(strings.ToLower(m.ID)) {
				return m.ProviderID + "/" + m.ID
			}
		}
	}
	return ""
}
