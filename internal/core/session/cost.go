package session

// Prices are a model's USD prices per million tokens, as listed in the
// Model_Catalog. A zero CacheRead or CacheWrite price means the catalog does
// not list one; the input price is charged for those tokens instead.
type Prices struct {
	Input      float64
	Output     float64
	CacheRead  float64
	CacheWrite float64
	// Tiers override the prices when a request's total input exceeds
	// OverTokens, in ascending threshold order. A nil field keeps the price
	// below it.
	Tiers []PriceTier
}

// PriceTier is one context-size price override.
type PriceTier struct {
	OverTokens int64
	Input      *float64
	Output     *float64
	CacheRead  *float64
	CacheWrite *float64
}

// tiered applies every tier whose threshold the total input strictly
// exceeds, in order, each field falling back to the price below it.
func (p Prices) tiered(input int64) Prices {
	for _, t := range p.Tiers {
		if input <= t.OverTokens {
			continue
		}
		if t.Input != nil {
			p.Input = *t.Input
		}
		if t.Output != nil {
			p.Output = *t.Output
		}
		if t.CacheRead != nil {
			p.CacheRead = *t.CacheRead
		}
		if t.CacheWrite != nil {
			p.CacheWrite = *t.CacheWrite
		}
	}
	return p
}

// MessageCost returns the USD cost of one response. input is the total input,
// cacheRead and cacheWrite are the parts of it served from and written to the
// prompt cache:
//
//	((input − cacheRead − cacheWrite)·Input + cacheRead·CacheRead +
//	 cacheWrite·CacheWrite + output·Output) / 1e6
//
// Negative counts are read as zero, and cache counts above the input are cut
// to it, so the uncached input is never negative.
func MessageCost(p Prices, input, output, cacheRead, cacheWrite int64) float64 {
	input, output = max(input, 0), max(output, 0)
	cacheRead = min(max(cacheRead, 0), input)
	cacheWrite = min(max(cacheWrite, 0), input-cacheRead)
	p = p.tiered(input)
	cr, cw := p.CacheRead, p.CacheWrite
	if cr == 0 {
		cr = p.Input
	}
	if cw == 0 {
		cw = p.Input
	}
	plain := input - cacheRead - cacheWrite
	return (float64(plain)*p.Input + float64(cacheRead)*cr + float64(cacheWrite)*cw + float64(output)*p.Output) / 1e6
}
