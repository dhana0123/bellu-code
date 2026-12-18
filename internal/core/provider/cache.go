package provider

import "strings"

// MaxCacheMarks is the most prompt cache marks one request may carry.
const MaxCacheMarks = 4

// MaxCacheKeyLen is the longest prompt cache key OpenAI-style APIs accept,
// in characters.
const MaxCacheKeyLen = 64

// CachePlan tells adapters where the stable prefix of a request ends. The
// zero value is the default policy: caching on, with marks on the last tool,
// the first and last system block and the last message.
type CachePlan struct {
	Off      bool   // caching is off for the provider or model
	Key      string // session affinity id: parent id for a child, source id for a fork, else session id
	Tools    bool   // mark the last tool definition
	System   bool   // mark the first and the last system block
	TailMsgs int    // mark the last N messages
	TTL      string // optional cache lifetime, for example "1h"
}

// defaultPlan reports whether c names no positions, which selects the
// default placement.
func (c CachePlan) defaultPlan() bool { return !c.Tools && !c.System && c.TailMsgs <= 0 }

// CacheMarks lists the positions an adapter marks. System and Messages hold
// indices into the adapter's own system blocks and wire messages.
type CacheMarks struct {
	Tool     bool
	System   []int
	Messages []int
}

// Count is the number of marks.
func (m CacheMarks) Count() int {
	n := len(m.System) + len(m.Messages)
	if m.Tool {
		n++
	}
	return n
}

// HasSystem reports whether system block i is marked.
func (m CacheMarks) HasSystem(i int) bool { return contains(m.System, i) }

// HasMessage reports whether wire message i is marked.
func (m CacheMarks) HasMessage(i int) bool { return contains(m.Messages, i) }

func contains(xs []int, i int) bool {
	for _, x := range xs {
		if x == i {
			return true
		}
	}
	return false
}

// Marks places the plan on a request with the given number of tools, system
// blocks and messages. Marks go to tools first, then system, then messages,
// and stop at MaxCacheMarks.
func (c CachePlan) Marks(tools, system, messages int) CacheMarks {
	var m CacheMarks
	if c.Off {
		return m
	}
	if c.defaultPlan() {
		c.Tools, c.System, c.TailMsgs = true, true, 1
	}
	left := MaxCacheMarks
	if c.Tools && tools > 0 {
		m.Tool = true
		left--
	}
	if c.System && system > 0 {
		for _, i := range []int{0, system - 1} {
			if left > 0 && !contains(m.System, i) {
				m.System = append(m.System, i)
				left--
			}
		}
	}
	for i := max(messages-c.TailMsgs, 0); i < messages && left > 0; i++ {
		m.Messages = append(m.Messages, i)
		left--
	}
	return m
}

// GatewayMarks places the plan for a gateway that routes model to many
// upstreams. Only Anthropic models get the full plan; Qwen models get the
// system and last-message marks; every other model gets none, because their
// upstreams cache without marks.
func (c CachePlan) GatewayMarks(model string, tools, system, messages int) CacheMarks {
	id := strings.TrimPrefix(strings.ToLower(model), "~")
	switch {
	case strings.HasPrefix(id, "anthropic/"):
		return c.Marks(tools, system, messages)
	case strings.HasPrefix(id, "qwen/"), strings.HasPrefix(id, "alibaba/qwen"):
		if c.Off {
			return CacheMarks{}
		}
		return CachePlan{System: true, TailMsgs: 1}.Marks(0, system, messages)
	}
	return CacheMarks{}
}

// CacheKey is the prompt cache key to send, cut to MaxCacheKeyLen
// characters, or "" when caching is off or no key is set.
func (c CachePlan) CacheKey() string {
	if c.Off || c.Key == "" {
		return ""
	}
	if r := []rune(c.Key); len(r) > MaxCacheKeyLen {
		return string(r[:MaxCacheKeyLen])
	}
	return c.Key
}

// CacheOption is the request option that controls caching: "none" turns it
// off, any other string is the cache lifetime. Adapters never send it.
const CacheOption = "cache"

// SplitCacheOption reads CacheOption from opts into plan and returns the
// options without it. opts is not changed.
func SplitCacheOption(plan CachePlan, opts map[string]any) (CachePlan, map[string]any) {
	v, ok := opts[CacheOption]
	if !ok {
		return plan, opts
	}
	if s, ok := v.(string); ok {
		switch s = strings.TrimSpace(s); s {
		case "none":
			plan.Off = true
		case "", "auto":
		default:
			plan.TTL = s
		}
	}
	rest := make(map[string]any, len(opts)-1)
	for k, val := range opts {
		if k != CacheOption {
			rest[k] = val
		}
	}
	return plan, rest
}
