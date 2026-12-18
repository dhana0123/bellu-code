package agent

import "context"

// PrecomputeStart exposes precomputeStart to the tests.
var PrecomputeStart = precomputeStart

// TextWrapUp exposes the step-limit wrap-up text to the tests.
const TextWrapUp = textWrapUp

// WaitPrecompute blocks until the held background summary, if any, has
// returned, or ctx is done.
func (r *Runner) WaitPrecompute(ctx context.Context) error {
	r.pmu.Lock()
	p := r.pre
	r.pmu.Unlock()
	if p == nil {
		return nil
	}
	select {
	case <-p.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
