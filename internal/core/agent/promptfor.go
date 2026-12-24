package agent

// PromptFor returns the system prompt a turn of agent a sends to the given
// model (see promptFor).
func PromptFor(a Agent, providerID, modelID string) string {
	return promptFor(a, providerID, modelID)
}

// PromptForModel is PromptFor with the catalog name and family of the model.
func PromptForModel(a Agent, providerID, modelID, name, family string) string {
	return promptForModel(a, providerID, modelID, name, family)
}
