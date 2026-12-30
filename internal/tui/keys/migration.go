package keys

import (
	"sort"
	"strings"
)

// MigrationRow describes one action whose default Chord_List changed with the
// reference chords (Requirement 3.5). Old and New are the whole lists in the
// canonical spelling; an empty New means the action is reachable from the
// Command_Palette only. Now names the actions that took over an old chord that
// the action itself no longer has.
type MigrationRow struct {
	Action Action
	Title  string
	Old    []string
	New    []string
	Now    []string
}

// NewText is the New list as shown to the user.
func (r MigrationRow) NewText() string {
	if len(r.New) == 0 {
		return "palette only"
	}
	return strings.Join(r.New, ", ")
}

// OldText is the Old list as shown to the user.
func (r MigrationRow) OldText() string {
	if len(r.Old) == 0 {
		return "none"
	}
	return strings.Join(r.Old, ", ")
}

// canonChord spells a chord as the defaults spell it now.
func canonChord(s string) string {
	q, err := ParseSeq(s)
	if err != nil {
		return s
	}
	return q.String()
}

// defaultChords returns the canonical default chords of every action, over all
// contexts, in binding order.
func defaultChords() map[Action][]string {
	out := map[Action][]string{}
	for _, b := range Defaults() {
		for _, s := range b.Seqs {
			c := s.String()
			if !containsStr(out[b.Action], c) {
				out[b.Action] = append(out[b.Action], c)
			}
		}
	}
	return out
}

func containsStr(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// Migration lists every action whose default Chord_List differs from the
// previous defaults, computed from the current default table and the recorded
// previous one. Rows follow the registry order.
func Migration() []MigrationRow {
	cur := defaultChords()
	titles := map[Action]string{}
	order := map[Action]int{}
	for i, in := range Registry() {
		titles[in.Action] = in.Title
		order[in.Action] = i
	}
	owners := map[string][]Action{}
	for a, cs := range cur {
		for _, c := range cs {
			owners[c] = append(owners[c], a)
		}
	}
	for _, list := range owners {
		sort.Slice(list, func(i, j int) bool { return order[list[i]] < order[list[j]] })
	}
	var rows []MigrationRow
	for _, od := range oldDefaults {
		old := make([]string, 0, len(od.Chords))
		for _, c := range od.Chords {
			old = append(old, canonChord(c))
		}
		now := cur[od.Action]
		if sameSet(old, now) {
			continue
		}
		title := titles[od.Action]
		if title == "" {
			title = od.Title
		}
		row := MigrationRow{Action: od.Action, Title: title, Old: old, New: append([]string(nil), now...)}
		seen := map[Action]bool{}
		for _, c := range old {
			if containsStr(now, c) {
				continue
			}
			for _, o := range owners[c] {
				if o != od.Action && !seen[o] {
					seen[o] = true
					t := titles[o]
					if t == "" {
						t = string(o)
					}
					row.Now = append(row.Now, c+" is now "+t)
				}
			}
		}
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		oi, iok := order[rows[i].Action]
		oj, jok := order[rows[j].Action]
		if iok != jok {
			return iok
		}
		return oi < oj
	})
	return rows
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for _, x := range a {
		if !containsStr(b, x) {
			return false
		}
	}
	return true
}
