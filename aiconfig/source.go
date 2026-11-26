package aiconfig

// roleUser is the message role that carries the user prompt. Matching is exact and
// case-sensitive, with no trimming: the schema leaves the role set open (any role the provider
// defines is allowed), so a differently cased or padded role is simply not a user message rather
// than an error.
const roleUser = "user"

// fromConfigValue builds an LlmCall from a config value map already deserialized from JSON. Each
// field is pulled and coerced independently; a coercion failure on one field unsets only that
// field and never affects sibling fields. value may be nil, treated as empty.
//
// Two schemas are read, because a field can be written either way:
//
//   - The current schema nests the prompt under "prompt" ("system" and "messages") and the
//     sampling parameters under "model_parameters".
//   - Configs written before those objects existed carry "system_prompt", "user_prompt",
//     "temperature", "max_tokens" and "top_p" flat at the top level.
//
// "provider", "model" and "effort" are top-level in both. The two are aliases of one another
// rather than alternatives: each pair is resolved once, from the current field when it holds a
// valid value and from the legacy one otherwise, and both halves of the pair are then populated
// with that result. So a legacy config still yields a Prompt and a ModelParameters map, a current
// config still yields SystemPrompt and Temperature, and a config mid-migration that carries both
// resolves each field on its own.
//
// Note that falling back to the legacy field happens on an invalid current value, not only an
// absent one — a malformed "model_parameters"."max_tokens" is replaced by a valid top-level
// "max_tokens" — whereas an empty string or an empty list is a value the config supplies, and so
// wins over its legacy counterpart.
func fromConfigValue(value map[string]any) *LlmCall {
	prompt, systemPrompt, userPrompt := resolvePrompt(value)
	parameters, temperature, maxTokens, topP := resolveModelParameters(value)

	return &LlmCall{
		Provider:         asString(value["provider"]),
		Model:            asString(value["model"]),
		Effort:           asString(value["effort"]),
		Prompt:           prompt,
		Limits:           parseLimits(value["limits"]),
		ModelParameters:  parameters,
		Tools:            parseTools(value["tools"]),
		CustomProperties: asMap(value["custom_properties"]),

		SystemPrompt: systemPrompt,
		UserPrompt:   userPrompt,
		Temperature:  temperature,
		MaxTokens:    maxTokens,
		TopP:         topP,
	}
}

// resolvePrompt resolves the "prompt" object together with its two legacy aliases, returning the
// prompt, the system prompt and the user prompt. The prompt is nil only when neither schema
// supplies a system prompt or a message list: a config that sets just one of the two still gets a
// Prompt, with the other half unset.
//
// The legacy "user_prompt" stands in for a missing or malformed message list as a single user
// message, which is what it has always meant, so a legacy config reads the same either way.
func resolvePrompt(value map[string]any) (*Prompt, string, string) {
	raw := asMap(value["prompt"])

	system, hasSystem := asStringOK(raw["system"])
	if !hasSystem {
		system, hasSystem = asStringOK(value["system_prompt"])
	}

	messages, hasMessages := parseMessages(raw["messages"])
	if !hasMessages {
		if legacy, ok := asStringOK(value["user_prompt"]); ok {
			messages, hasMessages = []Message{{Role: roleUser, Content: legacy}}, true
		}
	}

	if !hasSystem && !hasMessages {
		return nil, "", ""
	}
	return &Prompt{System: system, Messages: messages}, system, latestUserMessage(messages)
}

// parseMessages coerces the "prompt"."messages" list, reporting whether it was usable at all so
// that an unusable one can fall back to the legacy "user_prompt".
//
// It is all-or-nothing: an entry that is not an object, or whose "role" or "content" is not a
// string, discards the whole list rather than being skipped. A partially read conversation would
// silently send a different call than the config describes, which is worse than ignoring a
// malformed list and falling back.
func parseMessages(v any) ([]Message, bool) {
	items := asSlice(v)
	if items == nil {
		return nil, false
	}

	messages := make([]Message, 0, len(items))
	for _, item := range items {
		entry := asMap(item)
		if entry == nil {
			return nil, false
		}
		role, hasRole := asStringOK(entry["role"])
		content, hasContent := asStringOK(entry["content"])
		if !hasRole || !hasContent {
			return nil, false
		}
		messages = append(messages, Message{Role: role, Content: content})
	}
	return messages, true
}

// latestUserMessage returns the content of the last message authored by the user, which is what
// the deprecated UserPrompt alias means. It returns "" when the conversation holds no user
// message, and scans backwards so that trailing assistant turns are skipped rather than hiding
// the prompt.
func latestUserMessage(messages []Message) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == roleUser {
			return messages[i].Content
		}
	}
	return ""
}

// modelParameterAliases are the "model_parameters" keys that have a legacy top-level counterpart
// of the same name. Every other key of the object is carried through without being interpreted.
var modelParameterAliases = []string{"temperature", "max_tokens", "top_p"}

// resolveModelParameters resolves the three aliased sampling parameters and builds the
// "model_parameters" map to expose: a copy of the object as served, with each alias that resolved
// written back into it.
//
// Writing them back is what keeps the map and the three deprecated fields in agreement, in both
// directions: a parameter the config only set at the top level appears in the map, and a nested
// parameter that failed coercion is replaced there by the legacy value that stood in for it. The
// copy means neither the caller's edits nor these rewrites touch the config's raw value.
//
// The map is nil only when the config carries no "model_parameters" object and none of the three
// resolved from the legacy schema either.
func resolveModelParameters(value map[string]any) (map[string]any, *float64, *int, *float64) {
	raw := asMap(value["model_parameters"])

	var parameters map[string]any
	if raw != nil {
		parameters = make(map[string]any, len(raw)+len(modelParameterAliases))
		for key, item := range raw {
			parameters[key] = item
		}
	}
	set := func(key string, resolved any) {
		if parameters == nil {
			parameters = make(map[string]any, len(modelParameterAliases))
		}
		parameters[key] = resolved
	}

	temperature := asFloat64(raw["temperature"])
	if temperature == nil {
		temperature = asFloat64(value["temperature"])
	}
	if temperature != nil {
		set("temperature", *temperature)
	}

	// Truncated to an int, like MaxTokens itself, so the map agrees with the field it aliases.
	maxTokens := asInt(raw["max_tokens"])
	if maxTokens == nil {
		maxTokens = asInt(value["max_tokens"])
	}
	if maxTokens != nil {
		set("max_tokens", *maxTokens)
	}

	topP := asFloat64(raw["top_p"])
	if topP == nil {
		topP = asFloat64(value["top_p"])
	}
	if topP != nil {
		set("top_p", *topP)
	}

	return parameters, temperature, maxTokens, topP
}

// parseLimits coerces the "limits" object. It is non-nil whenever the config carries one, even an
// empty object, since "limits": {} is a config that declares no budgets rather than an absent
// section.
//
// The keys the schema names are promoted to their fields; every other key is kept verbatim in
// Extra, as is a named key holding the other type the schema allows, so nothing the config set is
// lost. A value that is neither a number nor a string is dropped, as the schema allows only those.
func parseLimits(v any) *Limits {
	raw := asMap(v)
	if raw == nil {
		return nil
	}

	limits := &Limits{}
	for key, item := range raw {
		switch key {
		case "max_run_tokens":
			if n := asInt(item); n != nil {
				limits.MaxRunTokens = n
				continue
			}
		case "max_session_tokens":
			if n := asInt(item); n != nil {
				limits.MaxSessionTokens = n
				continue
			}
		case "max_steps":
			if n := asInt(item); n != nil {
				limits.MaxSteps = n
				continue
			}
		case "fallback_response":
			if s, ok := asStringOK(item); ok {
				limits.FallbackResponse = s
				continue
			}
		}

		switch item.(type) {
		case string, float64, int, int64:
			if limits.Extra == nil {
				limits.Extra = make(map[string]any)
			}
			limits.Extra[key] = item
		}
	}
	return limits
}

// parseTools coerces the "tools" object. It yields nil unless "allowed" is a usable list of
// strings, so a config that sets no allowlist, or sets a malformed one, does not restrict tools.
func parseTools(v any) *Tools {
	allowed := asStringSlice(asMap(v)["allowed"])
	if allowed == nil {
		return nil
	}
	return &Tools{Allowed: allowed}
}
