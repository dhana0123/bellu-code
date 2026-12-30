package tools

import (
	"encoding/json"
	"fmt"
	"strings"
)

// jsonSummary turns a JSON tool result into short readable lines: a list (or
// an object with an `items` list) gives its count and the title of its first
// entries; another object gives its keys. ok is false when out is not JSON.
func jsonSummary(out string) ([]string, bool) {
	s := strings.TrimSpace(out)
	if s == "" || (s[0] != '{' && s[0] != '[') {
		return nil, false
	}
	var v any
	if json.Unmarshal([]byte(s), &v) != nil {
		return nil, false
	}
	var list []any
	switch x := v.(type) {
	case []any:
		list = x
	case map[string]any:
		items, ok := x["items"].([]any)
		if !ok {
			keys := make([]string, 0, len(x))
			for k := range x {
				keys = append(keys, k)
			}
			sortStrings(keys)
			return []string{"{" + strings.Join(keys, ", ") + "}"}, true
		}
		list = items
	default:
		return nil, false
	}
	lines := []string{fmt.Sprintf("%d %s", len(list), plural(len(list), "item", "items"))}
	for i, it := range list {
		if i == 5 {
			lines = append(lines, fmt.Sprintf("… %d more", len(list)-5))
			break
		}
		lines = append(lines, "• "+itemTitle(it))
	}
	return lines, true
}

// itemTitle is the most telling field of a list entry.
func itemTitle(it any) string {
	m, ok := it.(map[string]any)
	if !ok {
		b, _ := json.Marshal(it)
		return string(b)
	}
	var parts []string
	for _, k := range []string{"severity", "title", "name", "path", "file", "id"} {
		if s, ok := m[k].(string); ok && s != "" {
			parts = append(parts, s)
			if k != "severity" {
				break
			}
		}
	}
	if len(parts) == 0 {
		b, _ := json.Marshal(it)
		return string(b)
	}
	return strings.Join(parts, "  ")
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
