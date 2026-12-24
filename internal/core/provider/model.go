package provider

// SupportType is the kind of reasoning control a model offers.
type SupportType string

const (
	SupportEffort SupportType = "effort"
	SupportToggle SupportType = "toggle"
	SupportBudget SupportType = "budget_tokens"
)

// Support is one reasoning control of a model.
type Support struct {
	Type      SupportType
	Values    []string
	HasValues bool // false: use the protocol default list
	Min, Max  *int
}

// ModelInfo is what an adapter needs to shape a request for one model.
type ModelInfo struct {
	ProviderID     string
	ID             string // model id without provider prefix
	Package        string // route package specifier
	Family         string
	ContextLimit   int
	OutputLimit    int
	Reasoning      bool
	Supports       []Support // nil with Reasoning true: protocol default
	ReasoningField string    // catalog `interleaved`
	MaxTokensField string
}
