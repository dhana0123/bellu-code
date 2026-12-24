package agent

import "math"

const (
	// outputTokenFallback is used when the catalog has no output limit.
	outputTokenFallback = 32_000
	// outputTokenMax caps the limit however much the model allows.
	outputTokenMax = 256_000
	// outputTokenMin is the floor of the limit.
	outputTokenMin = 1_024
	// estimateError allows for the estimator running low on dense text.
	estimateError = 0.15
	// windowHeadroom is the share of the context window left unused when the
	// limit is fitted to the room left; providers count a few tokens more
	// than the estimate.
	windowHeadroom = 0.01
)

// OutputLimitFor is the output token limit of a main-turn request: the
// catalog output limit (32000 when 0), capped at 256000 and fitted to the
// room the prompt leaves in the context window, never below 1024.
// measured is the input token count a provider reported, estimated the
// count of text not yet measured (inflated by 15%). An unknown context
// limit (0) gives the requested limit.
func OutputLimitFor(contextLimit, outputLimit, measured, estimated int, headroom float64) int {
	requested := outputLimit
	if requested <= 0 {
		requested = outputTokenFallback
	}
	requested = min(requested, outputTokenMax)
	if contextLimit <= 0 {
		return requested
	}
	room := int(math.Floor(float64(contextLimit)*(1-headroom))) -
		measured - int(math.Ceil(float64(estimated)*(1+estimateError)))
	return min(requested, max(outputTokenMin, room))
}
