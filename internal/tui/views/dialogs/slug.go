package dialogs

import (
	"math/rand/v2"
	"strings"
)

// Slug converts a worktree name to a branch name: lower case, every run of
// characters other than ASCII letters and digits (a-z, 0-9) replaced by one hyphen, and no
// leading or trailing hyphen (Requirement 21.77). The result can be empty.
func Slug(s string) string {
	var b strings.Builder
	pendingHyphen := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if pendingHyphen && b.Len() > 0 {
				b.WriteByte('-')
			}
			pendingHyphen = false
			b.WriteByte(byte(r))
			continue
		}
		pendingHyphen = true
	}
	return b.String()
}

var (
	nameAdjectives = []string{"brave", "calm", "clever", "crisp", "eager", "gentle", "happy", "jolly",
		"keen", "lucky", "mellow", "nimble", "proud", "quiet", "rapid", "sunny", "swift", "witty"}
	nameNouns = []string{"badger", "comet", "dolphin", "ember", "falcon", "garden", "harbor", "island",
		"juniper", "kestrel", "lantern", "meadow", "otter", "pebble", "river", "sparrow", "tundra", "willow"}
)

// GenerateName returns a random two-word name such as "swift-otter". The words
// are drawn from r; a nil r uses the global source.
func GenerateName(r *rand.Rand) string {
	pick := func(list []string) string {
		if r == nil {
			return list[rand.IntN(len(list))]
		}
		return list[r.IntN(len(list))]
	}
	return pick(nameAdjectives) + "-" + pick(nameNouns)
}

// WorktreeBranch returns the branch name for the text typed in the worktree
// name dialog: its slug, or a generated name when the slug is empty.
func WorktreeBranch(input string, r *rand.Rand) string {
	if s := Slug(input); s != "" {
		return s
	}
	return GenerateName(r)
}
