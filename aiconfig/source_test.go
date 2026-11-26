package aiconfig

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
)

// The cases in this file mirror the JavaScript SDK's LlmCallParser spec, so the two SDKs resolve
// the two schemas identically. Values are written as encoding/json would produce them — float64
// for every JSON number — so the fixtures exercise the same coercions a real config does.

func f64(v float64) *float64 { return &v }
func intp(v int) *int        { return &v }

// show renders a payload with its pointer fields dereferenced, so a failure message reads as the
// payload rather than as a list of addresses.
func show(c *LlmCall) string {
	out, err := json.Marshal(c)
	if err != nil {
		return fmt.Sprintf("%+v", c)
	}
	return string(out)
}

// --- The legacy schema -------------------------------------------------------------------------

// TestFromConfigValue_LegacySchemaSetsCurrentAliases is the JS spec's "coerces the legacy schema,
// setting its aliases in the current schema": a config written before "prompt" and
// "model_parameters" existed still yields both.
func TestFromConfigValue_LegacySchemaSetsCurrentAliases(t *testing.T) {
	got := fromConfigValue(map[string]any{
		"provider":      "openai",
		"model":         "gpt-4",
		"system_prompt": "hello system prompt",
		"user_prompt":   "hello user prompt",
		"temperature":   0.5,
		"max_tokens":    float64(100),
		"top_p":         0.9,
	})

	want := &LlmCall{
		Provider: "openai",
		Model:    "gpt-4",
		Prompt: &Prompt{
			System:   "hello system prompt",
			Messages: []Message{{Role: "user", Content: "hello user prompt"}},
		},
		ModelParameters: map[string]any{"temperature": 0.5, "max_tokens": 100, "top_p": 0.9},
		SystemPrompt:    "hello system prompt",
		UserPrompt:      "hello user prompt",
		Temperature:     f64(0.5),
		MaxTokens:       intp(100),
		TopP:            f64(0.9),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("fromConfigValue() = %s, want %s", show(got), show(want))
	}
}

// --- The current schema ------------------------------------------------------------------------

// TestFromConfigValue_CurrentSchemaSetsLegacyAliases is the JS spec's "coerces the current schema,
// setting its aliases in the legacy schema", over the schema's own example.
func TestFromConfigValue_CurrentSchemaSetsLegacyAliases(t *testing.T) {
	got := fromConfigValue(map[string]any{
		"provider": "anthropic",
		"model":    "claude-sonnet",
		"effort":   "medium",
		"prompt": map[string]any{
			"system": "hello system prompt",
			"messages": []any{
				map[string]any{"role": "user", "content": "first user message"},
				map[string]any{"role": "assistant", "content": "assistant message"},
				map[string]any{"role": "user", "content": "last user message"},
			},
		},
		"limits": map[string]any{
			"max_run_tokens":     float64(1000),
			"max_session_tokens": float64(5000),
			"max_steps":          float64(3),
			"fallback_response":  "sorry",
			"custom":             1.5,
		},
		"guardrails":        map[string]any{"blocked_response": "blocked"},
		"model_parameters":  map[string]any{"temperature": 0.3, "max_tokens": float64(200), "top_p": 0.8, "stop": []any{"\n"}},
		"tools":             map[string]any{"allowed": []any{"search", "calculator"}},
		"custom_properties": map[string]any{"team": "support"},
	})

	want := &LlmCall{
		Provider: "anthropic",
		Model:    "claude-sonnet",
		Effort:   "medium",
		Prompt: &Prompt{
			System: "hello system prompt",
			Messages: []Message{
				{Role: "user", Content: "first user message"},
				{Role: "assistant", Content: "assistant message"},
				{Role: "user", Content: "last user message"},
			},
		},
		Limits: &Limits{
			MaxRunTokens:     intp(1000),
			MaxSessionTokens: intp(5000),
			MaxSteps:         intp(3),
			FallbackResponse: "sorry",
			Extra:            map[string]any{"custom": 1.5},
		},
		ModelParameters:  map[string]any{"temperature": 0.3, "max_tokens": 200, "top_p": 0.8, "stop": []any{"\n"}},
		Tools:            &Tools{Allowed: []string{"search", "calculator"}},
		CustomProperties: map[string]any{"team": "support"},
		SystemPrompt:     "hello system prompt",
		UserPrompt:       "last user message", // the latest user message, not the first
		Temperature:      f64(0.3),
		MaxTokens:        intp(200),
		TopP:             f64(0.8),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("fromConfigValue() = %s, want %s", show(got), show(want))
	}
}

// TestFromConfigValue_GuardrailsAreNotExposed pins the decision that guardrails stay out of the
// payload for now: they are reachable only through the config's raw value.
func TestFromConfigValue_GuardrailsAreNotExposed(t *testing.T) {
	value := map[string]any{
		"guardrails": map[string]any{
			"blocked_response": "I can't help with that.",
			"policies":         map[string]any{"pii": map[string]any{"enabled": true, "action": "redact"}},
		},
	}

	// No field of the payload is populated from guardrails, and nothing about them fails the parse.
	if got := fromConfigValue(value); !reflect.DeepEqual(got, &LlmCall{}) {
		t.Errorf("fromConfigValue() = %s, want an all-unset LlmCall", show(got))
	}
}

// --- Precedence between the two schemas --------------------------------------------------------

// TestFromConfigValue_CurrentSchemaWinsKeepingAliasesConsistent is the JS spec's "current schema
// fields take precedence over legacy ones, keeping aliases consistent".
func TestFromConfigValue_CurrentSchemaWinsKeepingAliasesConsistent(t *testing.T) {
	value := map[string]any{
		"system_prompt": "legacy system",
		"user_prompt":   "legacy user",
		"temperature":   0.1,
		"max_tokens":    float64(10),
		"top_p":         0.2,
		"prompt": map[string]any{
			"system":   "current system",
			"messages": []any{map[string]any{"role": "assistant", "content": "no user message"}},
		},
		"model_parameters": map[string]any{"temperature": 0.9, "max_tokens": "invalid", "seed": float64(7)},
	}
	got := fromConfigValue(value)

	wantPrompt := &Prompt{System: "current system", Messages: []Message{{Role: "assistant", Content: "no user message"}}}
	if !reflect.DeepEqual(got.Prompt, wantPrompt) {
		t.Errorf("Prompt = %+v, want %+v", got.Prompt, wantPrompt)
	}
	if got.SystemPrompt != "current system" {
		t.Errorf("SystemPrompt = %q, want the current schema's value", got.SystemPrompt)
	}
	// The message list was usable, so it is not replaced by the legacy user_prompt — and it holds
	// no user message, which leaves the alias unset.
	if got.UserPrompt != "" {
		t.Errorf("UserPrompt = %q, want unset: prompt.messages has no user message", got.UserPrompt)
	}

	// A valid nested parameter wins; an invalid one is replaced by its legacy value, in the map as
	// well as in the field.
	wantParameters := map[string]any{"temperature": 0.9, "max_tokens": 10, "top_p": 0.2, "seed": float64(7)}
	if !reflect.DeepEqual(got.ModelParameters, wantParameters) {
		t.Errorf("ModelParameters = %v, want %v", got.ModelParameters, wantParameters)
	}
	if got.Temperature == nil || *got.Temperature != 0.9 {
		t.Errorf("Temperature = %v, want 0.9", got.Temperature)
	}
	if got.MaxTokens == nil || *got.MaxTokens != 10 {
		t.Errorf("MaxTokens = %v, want the legacy 10: model_parameters.max_tokens is invalid", got.MaxTokens)
	}
	if got.TopP == nil || *got.TopP != 0.2 {
		t.Errorf("TopP = %v, want the legacy 0.2: model_parameters omits it", got.TopP)
	}

	// The config's raw value is never mutated, even though model_parameters is rewritten.
	rawParameters := value["model_parameters"].(map[string]any)
	if !reflect.DeepEqual(rawParameters, map[string]any{"temperature": 0.9, "max_tokens": "invalid", "seed": float64(7)}) {
		t.Errorf("the raw value was mutated: %v", rawParameters)
	}
}

// TestFromConfigValue_ReturnedModelParametersAreACopy checks that a caller editing the exposed map
// cannot reach the config's raw value either.
func TestFromConfigValue_ReturnedModelParametersAreACopy(t *testing.T) {
	raw := map[string]any{"temperature": 0.3, "stop": []any{"\n"}}
	value := map[string]any{"model_parameters": raw}

	got := fromConfigValue(value)
	got.ModelParameters["temperature"] = 99.0
	got.ModelParameters["added"] = true

	if raw["temperature"] != 0.3 || len(raw) != 2 {
		t.Errorf("editing ModelParameters reached the raw value: %v", raw)
	}
}

// TestFromConfigValue_EmptyStringWinsOverItsLegacyAlias pins that an empty string is a value the
// config supplies, not an absent one: it overrides the legacy field rather than falling back.
func TestFromConfigValue_EmptyStringWinsOverItsLegacyAlias(t *testing.T) {
	got := fromConfigValue(map[string]any{
		"system_prompt": "legacy system",
		"prompt":        map[string]any{"system": ""},
	})

	if got.SystemPrompt != "" {
		t.Errorf("SystemPrompt = %q, want \"\": an explicitly empty prompt.system wins", got.SystemPrompt)
	}
	if got.Prompt == nil || got.Prompt.System != "" {
		t.Errorf("Prompt = %+v, want a prompt with an empty System", got.Prompt)
	}
}

// TestFromConfigValue_LegacyUserPromptStandsInForAMalformedMessageList checks the one case where a
// malformed current value falls back to the legacy schema rather than unsetting the field.
func TestFromConfigValue_LegacyUserPromptStandsInForAMalformedMessageList(t *testing.T) {
	got := fromConfigValue(map[string]any{
		"user_prompt": "legacy user",
		"prompt":      map[string]any{"messages": "not a list"},
	})

	want := []Message{{Role: "user", Content: "legacy user"}}
	if got.Prompt == nil || !reflect.DeepEqual(got.Prompt.Messages, want) {
		t.Errorf("Prompt.Messages = %+v, want the legacy user_prompt as a single user message", got.Prompt)
	}
	if got.UserPrompt != "legacy user" {
		t.Errorf("UserPrompt = %q, want %q", got.UserPrompt, "legacy user")
	}
}

// --- Malformed and absent values ---------------------------------------------------------------

// TestFromConfigValue_OmitsInvalidCurrentSchemaFields is the JS spec's "omits invalid fields of the
// current schema".
func TestFromConfigValue_OmitsInvalidCurrentSchemaFields(t *testing.T) {
	got := fromConfigValue(map[string]any{
		"effort": float64(1),
		"prompt": map[string]any{
			"system": float64(2),
			// The second message has no content, which discards the whole list.
			"messages": []any{
				map[string]any{"role": "user", "content": "ok"},
				map[string]any{"role": "user"},
			},
		},
		"limits":            map[string]any{"max_steps": float64(3), "max_run_tokens": "1000", "bad": true, "unset": nil},
		"model_parameters":  []any{float64(1), float64(2)},
		"tools":             map[string]any{"allowed": []any{"a", float64(1)}},
		"custom_properties": "x",
	})

	if got.Effort != "" {
		t.Errorf("Effort = %q, want unset", got.Effort)
	}
	if got.Prompt != nil {
		t.Errorf("Prompt = %+v, want nil: neither half is usable and there is no legacy value", got.Prompt)
	}
	// A named key holding the other allowed type is kept in Extra rather than dropped; a boolean
	// and a null are dropped, as the schema allows only numbers and strings.
	wantLimits := &Limits{MaxSteps: intp(3), Extra: map[string]any{"max_run_tokens": "1000"}}
	if !reflect.DeepEqual(got.Limits, wantLimits) {
		t.Errorf("Limits = %+v, want %+v", got.Limits, wantLimits)
	}
	if got.ModelParameters != nil {
		t.Errorf("ModelParameters = %v, want nil", got.ModelParameters)
	}
	if got.Tools != nil {
		t.Errorf("Tools = %+v, want nil: one non-string entry discards the allowlist", got.Tools)
	}
	if got.CustomProperties != nil {
		t.Errorf("CustomProperties = %v, want nil", got.CustomProperties)
	}

	// Positive control: the same fields bind when they are well-formed.
	ok := fromConfigValue(map[string]any{
		"tools":             map[string]any{"allowed": []any{"a"}},
		"custom_properties": map[string]any{"x": float64(1)},
	})
	if ok.Tools == nil || !reflect.DeepEqual(ok.Tools.Allowed, []string{"a"}) {
		t.Errorf("Tools = %+v, want the allowlist", ok.Tools)
	}
	if !reflect.DeepEqual(ok.CustomProperties, map[string]any{"x": float64(1)}) {
		t.Errorf("CustomProperties = %v", ok.CustomProperties)
	}
}

// TestFromConfigValue_EmptyValueYieldsAnAllUnsetPayload is the JS spec's "yields an all-undefined
// schema for an empty value". A nil map is treated the same.
func TestFromConfigValue_EmptyValueYieldsAnAllUnsetPayload(t *testing.T) {
	for _, value := range []map[string]any{{}, nil} {
		got := fromConfigValue(value)
		if got == nil {
			t.Fatal("fromConfigValue() = nil, want a non-nil payload")
		}
		if !reflect.DeepEqual(got, &LlmCall{}) {
			t.Errorf("fromConfigValue(%v) = %s, want every field unset", value, show(got))
		}
	}
}

// TestFromConfigValue_EmptyObjectsAreNotAbsentOnes pins the difference between a section the config
// leaves out and one it provides empty.
func TestFromConfigValue_EmptyObjectsAreNotAbsentOnes(t *testing.T) {
	got := fromConfigValue(map[string]any{
		"limits":   map[string]any{},
		"prompt":   map[string]any{"messages": []any{}},
		"tools":    map[string]any{"allowed": []any{}},
		"effort":   "",
		"provider": "",
	})

	if got.Limits == nil || !reflect.DeepEqual(got.Limits, &Limits{}) {
		t.Errorf("Limits = %+v, want a non-nil Limits with no budget set", got.Limits)
	}
	if got.Prompt == nil || got.Prompt.Messages == nil || len(got.Prompt.Messages) != 0 {
		t.Errorf("Prompt = %+v, want a prompt with an empty, non-nil Messages", got.Prompt)
	}
	// An empty allowlist allows no tool, which is not the same as not restricting tools.
	if got.Tools == nil || got.Tools.Allowed == nil || len(got.Tools.Allowed) != 0 {
		t.Errorf("Tools = %+v, want a non-nil Tools allowing nothing", got.Tools)
	}
}

// TestFromConfigValue_ToolsWithoutAnAllowlistIsUnset covers "tools" present but carrying nothing
// usable: the config does not restrict tools.
func TestFromConfigValue_ToolsWithoutAnAllowlistIsUnset(t *testing.T) {
	for _, tools := range []any{map[string]any{}, map[string]any{"allowed": nil}, "not an object", nil} {
		if got := fromConfigValue(map[string]any{"tools": tools}); got.Tools != nil {
			t.Errorf("fromConfigValue(tools: %v).Tools = %+v, want nil", tools, got.Tools)
		}
	}
}

// TestFromConfigValue_MalformedMessagesDiscardTheWholeList pins the all-or-nothing rule, which
// matches JavaScript: a partially read conversation would silently send a different call.
func TestFromConfigValue_MalformedMessagesDiscardTheWholeList(t *testing.T) {
	cases := map[string]any{
		"an entry that is not an object": []any{map[string]any{"role": "user", "content": "ok"}, "nope"},
		"a non-string role":              []any{map[string]any{"role": float64(1), "content": "ok"}},
		"a non-string content":           []any{map[string]any{"role": "user", "content": float64(1)}},
		"a missing role":                 []any{map[string]any{"content": "ok"}},
		"not a list at all":              "nope",
	}
	for name, messages := range cases {
		t.Run(name, func(t *testing.T) {
			got := fromConfigValue(map[string]any{"prompt": map[string]any{"messages": messages}})
			if got.Prompt != nil {
				t.Errorf("Prompt = %+v, want nil", got.Prompt)
			}
			if got.UserPrompt != "" {
				t.Errorf("UserPrompt = %q, want unset", got.UserPrompt)
			}
		})
	}
}

// --- The UserPrompt alias ----------------------------------------------------------------------

// TestFromConfigValue_UserPromptIsTheLatestUserMessage covers how the deprecated alias is derived
// from a conversation.
func TestFromConfigValue_UserPromptIsTheLatestUserMessage(t *testing.T) {
	cases := []struct {
		name     string
		messages []any
		want     string
	}{
		{
			name: "the last user message, not the first",
			messages: []any{
				map[string]any{"role": "user", "content": "first"},
				map[string]any{"role": "user", "content": "second"},
			},
			want: "second",
		},
		{
			name: "trailing assistant turns are skipped",
			messages: []any{
				map[string]any{"role": "user", "content": "the prompt"},
				map[string]any{"role": "assistant", "content": "an answer"},
			},
			want: "the prompt",
		},
		{
			name:     "a role is matched exactly, with no case folding or trimming",
			messages: []any{map[string]any{"role": "User", "content": "ignored"}, map[string]any{"role": " user ", "content": "ignored"}},
			want:     "",
		},
		{
			name:     "no user message at all",
			messages: []any{map[string]any{"role": "assistant", "content": "an answer"}},
			want:     "",
		},
		{
			name:     "an empty content is still the user's message",
			messages: []any{map[string]any{"role": "user", "content": ""}},
			want:     "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := fromConfigValue(map[string]any{"prompt": map[string]any{"messages": c.messages}})
			if got.UserPrompt != c.want {
				t.Errorf("UserPrompt = %q, want %q", got.UserPrompt, c.want)
			}
		})
	}
}

// --- Aliased parameters ------------------------------------------------------------------------

// TestFromConfigValue_MaxCompletionTokensIsNotAliased checks that only "max_tokens" feeds the
// MaxTokens alias: a provider's own spelling is carried through the map but not interpreted.
func TestFromConfigValue_MaxCompletionTokensIsNotAliased(t *testing.T) {
	got := fromConfigValue(map[string]any{
		"model_parameters": map[string]any{"max_completion_tokens": float64(4096)},
	})

	if got.MaxTokens != nil {
		t.Errorf("MaxTokens = %v, want unset: only max_tokens is aliased", got.MaxTokens)
	}
	if got.ModelParameters["max_completion_tokens"] != float64(4096) {
		t.Errorf("ModelParameters = %v, want max_completion_tokens carried through", got.ModelParameters)
	}
}

// TestFromConfigValue_LimitsDoNotFeedMaxTokens pins that the per-call cap comes from
// "model_parameters" only: the budgets in "limits" span a whole run or session.
func TestFromConfigValue_LimitsDoNotFeedMaxTokens(t *testing.T) {
	got := fromConfigValue(map[string]any{
		"limits": map[string]any{"max_run_tokens": float64(60000), "max_session_tokens": float64(500000)},
	})

	if got.MaxTokens != nil {
		t.Errorf("MaxTokens = %v, want unset", got.MaxTokens)
	}
	if got.ModelParameters != nil {
		t.Errorf("ModelParameters = %v, want nil: limits are not parameters", got.ModelParameters)
	}
}

// TestFromConfigValue_LegacyParametersPopulateTheMapWithoutANestedObject covers a legacy-only
// config: the map is built from the aliases alone.
func TestFromConfigValue_LegacyParametersPopulateTheMapWithoutANestedObject(t *testing.T) {
	got := fromConfigValue(map[string]any{"temperature": 0.5, "top_p": 0.9})

	want := map[string]any{"temperature": 0.5, "top_p": 0.9}
	if !reflect.DeepEqual(got.ModelParameters, want) {
		t.Errorf("ModelParameters = %v, want %v", got.ModelParameters, want)
	}
}
