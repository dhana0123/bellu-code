package keys

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
)

// PaletteItem is one palette row.
type PaletteItem struct {
	Action Action
	Title  string
	// Group is the group heading, shown as a column while searching.
	Group string
	Key   string // current primary key, empty when unbound
	// Keys are the chords shown on the row: at most MaxHintChords.
	Keys  []string
	Score int
}

// MaxHintChords is the number of chords a palette row shows (Requirement 2.6).
const MaxHintChords = 2

// Hint is the chord column of the row: up to MaxHintChords chords separated
// by a comma.
func (p PaletteItem) Hint() string { return strings.Join(p.Keys, ", ") }

// PaletteResult is the ranked list. Empty is true when a non-empty query
// matched nothing, so the view can show its empty-state row.
type PaletteResult struct {
	Items []PaletteItem
	Empty bool
}

// Palette lists the Command_Palette rows. An empty query lists the Suggested
// group first, then the groups in order. A query hides the Suggested group,
// ranks the rows by fuzzy score over the title and appends the settings rows.
// Commands that are disabled or hidden are left out. Equal scores keep list
// order.
func Palette(res Resolved, query string) PaletteResult {
	q := []rune(strings.ToLower(strings.TrimSpace(query)))
	st := paletteState()
	titles := map[Action]string{}
	for _, info := range Registry() {
		titles[info.Action] = info.Title
	}
	row := func(a Action, group string) (PaletteItem, bool) {
		if Hidden(a) || Disabled(a) {
			return PaletteItem{}, false
		}
		title := displayTitle(a, titles[a])
		if tabActions[a] && !st.TabsOn {
			return PaletteItem{}, false
		}
		if n, ok := slotNumber(a); ok && !st.TabsOn {
			title = fmt.Sprintf("Switch to session in quick slot %d", n)
		}
		ks := res.Keys(a)
		if len(ks) > MaxHintChords {
			ks = ks[:MaxHintChords]
		}
		return PaletteItem{Action: a, Title: title, Group: group, Key: res.Display(a), Keys: ks}, true
	}
	var items []PaletteItem
	if len(q) == 0 {
		for _, a := range suggested(st) {
			if it, ok := row(a, GroupSuggested); ok {
				items = append(items, it)
			}
		}
	}
	for _, g := range paletteGroups {
		for _, a := range paletteSpec[g] {
			if it, ok := row(a, g); ok {
				items = append(items, it)
			}
		}
	}
	if len(q) > 0 {
		for _, s := range Settings {
			items = append(items, PaletteItem{Action: SettingAction(s.ID), Title: s.Title, Group: "Settings · " + s.Category})
		}
		kept := items[:0]
		for _, it := range items {
			sc, ok := fuzzyScore(q, []rune(strings.ToLower(it.Title)))
			if !ok {
				continue
			}
			it.Score = sc
			kept = append(kept, it)
		}
		items = kept
		sort.SliceStable(items, func(i, j int) bool { return items[i].Score > items[j].Score })
	}
	return PaletteResult{Items: items, Empty: len(items) == 0 && len(q) > 0}
}

// slotNumber returns n for the action of tab slot n.
func slotNumber(a Action) (int, bool) {
	for i, s := range tabSlots {
		if s == a {
			return i + 1, true
		}
	}
	return 0, false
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
