package codegraph

// Confidence is the confidence tag of a code-graph relation as the
// Observation_Batch stores it.
type Confidence string

const (
	// ConfExtracted marks a target found through a same-file definition or an
	// explicitly imported symbol (Requirement 14.6).
	ConfExtracted Confidence = "extracted"
	// ConfInferred marks a target found by unique cross-file name matching.
	ConfInferred Confidence = "inferred"
)

// Method says how a relation target was derived. The values are the Bellu
// names stored on cce relations.
type Method string

const (
	MethodCodeExtracted Method = "code_extracted"
	MethodCodeInferred  Method = "code_inferred"
)

// Method returns the derivation method that goes with c.
func (c Confidence) Method() Method {
	if c == ConfInferred {
		return MethodCodeInferred
	}
	return MethodCodeExtracted
}
