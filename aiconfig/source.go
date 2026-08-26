package aiconfig

// sourceLlmCallConfig is the intermediate representation of an LLM call config, produced by a
// best-effort, per-field coercion pass over the raw config value map. A malformed individual
// field never fails the whole factory call; it simply binds as nil/zero for that field.
type sourceLlmCallConfig struct {
	provider     string
	model        string
	systemPrompt string
	userPrompt   string
	temperature  *float64
	maxTokens    *int
	topP         *float64
}

// fromConfigValue builds a sourceLlmCallConfig from a config value map already deserialized from
// JSON. Each known scalar field is pulled and coerced independently; a coercion failure on one
// field nulls only that field and never affects sibling fields. value may be nil, treated as empty.
func fromConfigValue(value map[string]any) *sourceLlmCallConfig {
	return &sourceLlmCallConfig{
		provider:     asString(value["provider"]),
		model:        asString(value["model"]),
		systemPrompt: asString(value["system_prompt"]),
		userPrompt:   asString(value["user_prompt"]),
		temperature:  asFloat64(value["temperature"]),
		maxTokens:    asInt(value["max_tokens"]),
		topP:         asFloat64(value["top_p"]),
	}
}
