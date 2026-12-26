package keys

import (
	"sort"
	"strings"
	"unicode"
)

// PaletteItem is one palette row.
type PaletteItem struct {
	Action Action
	Title  string
	Key    string // current primary key, empty when unbound
	Score  int
}

// PaletteResult is the ranked list. Empty is true when a non-empty query
// matched nothing, so the view can show its empty-state row.
type PaletteResult struct {
	Items []PaletteItem
	Empty bool
}

// Palette ranks every registered action against query by fuzzy score over
// the title, case-insensitively. An empty query lists all actions in
// registry order. Equal scores keep registry order.
func Palette(res Resolved, query string) PaletteResult {
	q := []rune(strings.ToLower(strings.TrimSpace(query)))
	var items []PaletteItem
	for _, info := range Registry() {
		if Hidden(info.Action) {
			continue
		}
		it := PaletteItem{Action: info.Action, Title: displayTitle(info.Action, info.Title), Key: res.Display(info.Action)}
		if len(q) > 0 {
			s, ok := fuzzyScore(q, []rune(strings.ToLower(it.Title)))
			if !ok {
				continue
			}
			it.Score = s
		}
		items = append(items, it)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Score > items[j].Score })
	return PaletteResult{Items: items, Empty: len(items) == 0 && len(q) > 0}
}

// fuzzyScore matches q as a subsequence of t and returns the best score
// over all starting positions. Consecutive runs, word starts and a match
// at the beginning score higher; gaps and a late start score lower.
func fuzzyScore(q, t []rune) (int, bool) {
	best, found := 0, false
	for start := range t {
		if t[start] != q[0] {
			continue
		}
		s, ok := scoreFrom(q, t, start)
		if ok && (!found || s > best) {
			best, found = s, true
		}
	}
	return best, found
}

func scoreFrom(q, t []rune, start int) (int, bool) {
	score := 0
	prev := -2
	ti := start
	for _, r := range q {
		for ti < len(t) && t[ti] != r {
			ti++
		}
		if ti == len(t) {
			return 0, false
		}
		score += 10
		switch {
		case ti == prev+1:
			score += 15
		case prev >= 0:
			score -= ti - prev - 1
		}
		if ti == 0 {
			score += 20
		} else if !unicode.IsLetter(t[ti-1]) && !unicode.IsDigit(t[ti-1]) {
			score += 10
		}
		prev = ti
		ti++
	}
	score -= start
	// Prefer tighter titles when everything else is equal.
	score -= len(t) / 8
	return score, true
}

// HelpEntry is one line of the help list.
type HelpEntry struct {
	Action Action
	Title  string
	Keys   []string
}

// Help lists every action with its resolved keys, in registry order.
func Help(res Resolved) []HelpEntry {
	reg := Registry()
	out := make([]HelpEntry, 0, len(reg))
	for _, info := range reg {
		out = append(out, HelpEntry{Action: info.Action, Title: info.Title, Keys: res.Keys(info.Action)})
	}
	return out
}
