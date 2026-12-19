package agent

// PromptFor returns the system prompt a turn of agent a sends to the given
// model (see promptFor).
func PromptFor(a Agent, providerID, modelID string) string {
	return promptFor(a, providerID, modelID)
}
