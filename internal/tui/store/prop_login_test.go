package store

import (
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// lgModel is the reference precedence: cancel, complete, failed, timeout, continue.
func lgModel(cancel bool, st LoginStatus, elapsed int64) LoginDecision {
	if cancel {
		return LoginCancel
	}
	if st == LoginComplete {
		return LoginDone
	}
	if st == LoginFailed {
		return LoginFail
	}
	if elapsed >= 10*60*1000 {
		return LoginTimeout
	}
	return LoginContinue
}

// Feature: bellu-code-tui, Property 34: Provider login polling stops on the right condition
// **Validates: Requirements 11.5, 11.6, 11.7**
func TestPropLoginPollStepPrecedence(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		cancel := rapid.Bool().Draw(rt, "cancel")
		st := rapid.SampledFrom([]LoginStatus{LoginPending, LoginComplete, LoginFailed}).Draw(rt, "status")
		elapsed := rapid.Int64Range(0, 20*60*1000).Draw(rt, "elapsed")
		if got, want := LoginPollStep(cancel, st, elapsed), lgModel(cancel, st, elapsed); got != want {
			rt.Fatalf("LoginPollStep(%v,%s,%d) = %v, want %v", cancel, st, elapsed, got, want)
		}
	})
}

// Feature: bellu-code-tui, Property 34: Provider login polling stops on the right condition
// **Validates: Requirements 11.5, 11.6, 11.7**
func TestPropLoginPollLoop(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		maxPolls := (LoginTimeoutMS + LoginPollIntervalMS - 1) / LoginPollIntervalMS
		n := rapid.IntRange(1, maxPolls+50).Draw(rt, "n")
		results := make([]LoginStatus, n)
		cancelAt := make([]bool, n)
		for i := range results {
			results[i] = rapid.SampledFrom([]LoginStatus{LoginPending, LoginPending, LoginPending, LoginComplete, LoginFailed}).Draw(rt, "result")
			cancelAt[i] = rapid.IntRange(0, 9).Draw(rt, "cancel") == 0
		}
		var elapsed int64
		polls := 0
		var outcome LoginDecision = LoginContinue
		stopIdx := -1
		for i := 0; i < n; i++ {
			polls++
			d := LoginPollStep(cancelAt[i], results[i], elapsed)
			if want := lgModel(cancelAt[i], results[i], elapsed); d != want {
				rt.Fatalf("step %d: %v, want %v", i, d, want)
			}
			if d != LoginContinue {
				outcome, stopIdx = d, i
				break
			}
			elapsed += LoginPollIntervalMS
		}
		if polls > maxPolls+1 {
			rt.Fatalf("%d polls, max %d", polls, maxPolls+1)
		}
		// Every poll before the stop must have been a continue condition.
		end := stopIdx
		if end < 0 {
			end = n
		}
		for i := 0; i < end; i++ {
			if cancelAt[i] || results[i] != LoginPending || int64(i)*LoginPollIntervalMS >= LoginTimeoutMS {
				rt.Fatalf("poll %d should have stopped the loop", i)
			}
		}
		if stopIdx < 0 && polls > maxPolls {
			rt.Fatalf("loop ran past the timeout without stopping")
		}
		// Connected only on success.
		if outcome == LoginDone && (cancelAt[stopIdx] || results[stopIdx] != LoginComplete) {
			rt.Fatalf("marked connected without success")
		}
		if results[max(stopIdx, 0)] == LoginComplete && stopIdx >= 0 && !cancelAt[stopIdx] && outcome != LoginDone {
			rt.Fatalf("success not honored: %v", outcome)
		}
	})
}
