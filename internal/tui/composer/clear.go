package composer

// Clear removes all text and chips as one edit step. The removed text goes
// to the undo ring, so Undo restores it with its chips (Requirement 21.41).
// Clear touches nothing else: the Stash and the prompt history stay as they
// are. It reports whether the input held anything.
func (in *Input) Clear() bool {
	b := in.Buffer
	if len(b.g) == 0 {
		return false
	}
	b.record(kindOther)
	b.replace(0, len(b.g), nil)
	b.killPending = false
	return true
}
