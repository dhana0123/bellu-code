package timeline

// Step is one assistant message of a turn, as the speed needs it: the output
// tokens (output plus reasoning) and the creation and completion times in
// milliseconds. Completed is 0 while the message runs.
type Step struct {
	Tokens, Created, Completed int64
}

// TokensPerSecond is the sum of the tokens divided by the sum of the durations
// in seconds (Requirement 22.24). The Core message holds no first-token time,
// so the wait for the first token is part of the duration. ok is false when
// either sum is not positive or a step has no completion time.
func TokensPerSecond(steps []Step) (tps float64, ok bool) {
	var tokens, ms int64
	for _, s := range steps {
		if s.Completed <= 0 {
			return 0, false
		}
		if s.Tokens > 0 {
			tokens += s.Tokens
		}
		if d := s.Completed - s.Created; d > 0 {
			ms += d
		}
	}
	if tokens <= 0 || ms <= 0 {
		return 0, false
	}
	return float64(tokens) / (float64(ms) / 1000), true
}
