package variant

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// The two expressions of claudeInfo() in variant.ts.
var (
	claudeFamilyFirst  = regexp.MustCompile(`(?i)(?:claude-)?(opus|sonnet|haiku|fable|mythos)-(\d+)(?:[.-](\d+))?`)
	claudeVersionFirst = regexp.MustCompile(`(?i)claude-(\d+)(?:[.-](\d+))?-(opus|sonnet|haiku|fable|mythos)`)
)

type claude struct {
	family string // "" when the id names no Claude family
	major  int    // -1 when unknown (NaN in variant.ts)
	minor  int
	manual bool
	always bool
}

func claudeInfo(m provider.ModelInfo) claude {
	id := m.ID
	ff := claudeFamilyFirst.FindStringSubmatch(id)
	vf := claudeVersionFirst.FindStringSubmatch(id)
	group := func(g []string, i int) string {
		if g == nil || i >= len(g) {
			return ""
		}
		return g[i]
	}
	family := strings.ToLower(firstSet(group(ff, 1), group(vf, 3)))
	major := -1
	if s := firstSet(group(ff, 2), group(vf, 1)); s != "" {
		major, _ = strconv.Atoi(s)
	}
	minor := 0
	if s := firstSet(group(ff, 3), group(vf, 2)); s != "" {
		minor, _ = strconv.Atoi(s)
	}
	return claude{
		family: family,
		major:  major,
		minor:  minor,
		manual: (major == 3 && minor == 7) || (major == 4 && minor < 6),
		always: family == "fable" || family == "mythos" || strings.Contains(strings.ToLower(id), "mythos-preview"),
	}
}

// firstSet is `a ?? b` for optional regexp groups.
func firstSet(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// manualThinking ports manualThinking(): false when the budget would be under
// the 1024 minimum.
func manualThinking(m provider.ModelInfo) (overlay, bool) {
	tokens := min(16_000, m.OutputLimit-1)
	if tokens < 1024 {
		return overlay{}, false
	}
	return thinkingBudget(tokens), true
}

func anthropicMessages(m provider.ModelInfo, s provider.Support, _ []provider.Support) []Variant {
	info := claudeInfo(m)
	opus45 := info.family == "opus" && info.major == 4 && info.minor == 5
	switch s.Type {
	case provider.SupportEffort:
		if info.manual && !opus45 {
			return anthropicMessages(m, provider.Support{Type: provider.SupportBudget, Min: ptr(1024)}, nil)
		}
		enabled := overlay{settings: map[string]any{"thinking": adaptiveThinking()}}
		if opus45 {
			var ok bool
			if enabled, ok = manualThinking(m); !ok {
				return nil
			}
		}
		defaults := append(defaultEfforts(), "xhigh", "max")
		if info.major == 4 && info.minor == 6 {
			defaults = append(defaultEfforts(), "max")
		}
		var values []string
		for _, e := range valuesOr(s, defaults) {
			if !info.always || e != "none" {
				values = append(values, e)
			}
		}
		return efforts(values, func(e string) overlay {
			if e == "none" {
				return thinking("disabled", nil)
			}
			return overlay{settings: merge(enabled.settings, map[string]any{"effort": e})}
		})
	case provider.SupportToggle:
		if info.always {
			return nil
		}
		enabled := overlay{settings: map[string]any{"thinking": adaptiveThinking()}}
		if info.manual {
			var ok bool
			if enabled, ok = manualThinking(m); !ok {
				return nil
			}
		}
		return toggle(thinking("disabled", nil), enabled)
	case provider.SupportBudget:
		return budgets(m, s, thinkingBudget, anthropicOutputTokenMax)
	}
	return nil
}

func bedrockConverse(m provider.ModelInfo, s provider.Support, _ []provider.Support) []Variant {
	id := m.ID
	isClaude := strings.Contains(id, "anthropic")
	fields := func(f map[string]any) overlay {
		return overlay{body: map[string]any{"additionalModelRequestFields": f}}
	}
	switch s.Type {
	case provider.SupportEffort:
		return efforts(valuesOr(s, defaultEfforts()), func(e string) overlay {
			switch {
			case isClaude:
				f := map[string]any{"output_config": map[string]any{"effort": e}}
				if !claudeInfo(m).manual {
					f["thinking"] = adaptiveThinking()
				}
				return fields(f)
			case strings.Contains(id, "openai.gpt-oss"):
				return fields(map[string]any{"reasoning_effort": e})
			case strings.Contains(id, "openai.") || strings.Contains(id, "xai."):
				return fields(map[string]any{"reasoning": map[string]any{"effort": e}})
			}
			return fields(map[string]any{"reasoningConfig": map[string]any{"type": "enabled", "maxReasoningEffort": e}})
		})
	case provider.SupportToggle:
		if isClaude {
			return toggle(
				fields(map[string]any{"thinking": map[string]any{"type": "disabled"}}),
				fields(map[string]any{"thinking": adaptiveThinking()}),
			)
		}
		return toggle(
			fields(map[string]any{"reasoningConfig": map[string]any{"type": "disabled"}}),
			fields(map[string]any{"reasoningConfig": map[string]any{"type": "enabled"}}),
		)
	case provider.SupportBudget:
		// Claude's budget is a typed setting so the protocol can fit it under the output limit.
		if isClaude {
			return budgets(m, s, thinkingBudget, anthropicOutputTokenMax)
		}
		return budgets(m, s, func(tokens int) overlay {
			return fields(map[string]any{"reasoningConfig": map[string]any{"type": "enabled", "budgetTokens": tokens}})
		}, m.OutputLimit)
	}
	return nil
}
