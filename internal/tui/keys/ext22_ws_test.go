package keys

import "testing"

func TestWorkspaceActionsHaveUniqueLeaderKeysAndShowInThePalette(t *testing.T) {
	want := map[Action]string{ActWorkingDirectory: "<leader>ctrl+w", ActMoveDraft: "<leader>alt+n"}
	users := map[string][]Action{}
	for _, b := range Defaults() {
		for _, q := range b.Seqs {
			users[q.String()] = append(users[q.String()], b.Action)
		}
	}
	for a, key := range want {
		if Hidden(a) {
			t.Errorf("%s is hidden from the palette", a)
		}
		q, err := ParseSeq(key)
		if err != nil {
			t.Fatal(err)
		}
		if us := users[q.String()]; len(us) != 1 || us[0] != a {
			t.Errorf("%s is bound to %v", key, us)
		}
	}
}
