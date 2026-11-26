package aiconfig

import (
	"reflect"
	"testing"
)

func TestLlmCallParser_Parse_AllFieldsBound(t *testing.T) {
	source := NewParseSource(map[string]any{
		"provider": "openai", "model": "gpt-4", "system_prompt": "You are a helpful assistant", "user_prompt": "hi",
		"temperature": 0.5, "max_tokens": 100.0, "top_p": 0.9,
	})

	got, err := LlmCallParserInstance.Parse(source)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got == nil {
		t.Fatal("expected non-nil LlmCall")
	}
	if got.Provider != "openai" || got.Model != "gpt-4" || got.SystemPrompt != "You are a helpful assistant" || got.UserPrompt != "hi" {
		t.Errorf("unexpected string fields: %+v", got)
	}
	if got.Temperature == nil || *got.Temperature != 0.5 {
		t.Errorf("Temperature = %v, want 0.5", got.Temperature)
	}
	if got.MaxTokens == nil || *got.MaxTokens != 100 {
		t.Errorf("MaxTokens = %v, want 100", got.MaxTokens)
	}
	if got.TopP == nil || *got.TopP != 0.9 {
		t.Errorf("TopP = %v, want 0.9", got.TopP)
	}
}

func TestLlmCallParser_Parse_AbsentFieldsUnset(t *testing.T) {
	got, err := LlmCallParserInstance.Parse(NewParseSource(map[string]any{}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Provider != "" || got.Model != "" || got.SystemPrompt != "" || got.UserPrompt != "" {
		t.Errorf("expected empty strings, got %+v", got)
	}
	if got.Temperature != nil || got.MaxTokens != nil || got.TopP != nil {
		t.Errorf("expected nil numeric fields, got %+v", got)
	}
}

func TestLlmCallParser_Parse_MalformedFieldNullsOnlyThatField(t *testing.T) {
	got, err := LlmCallParserInstance.Parse(NewParseSource(map[string]any{
		"max_tokens": "not-a-number", "temperature": 0.7, "model": "gpt-4",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.MaxTokens != nil {
		t.Errorf("MaxTokens = %v, want nil", *got.MaxTokens)
	}
	if got.Temperature == nil || *got.Temperature != 0.7 {
		t.Errorf("Temperature = %v, want 0.7 (sibling unaffected)", got.Temperature)
	}
	if got.Model != "gpt-4" {
		t.Errorf("Model = %q, want gpt-4 (sibling unaffected)", got.Model)
	}
}

func TestLlmCallParser_Parse_MaxTokensTruncatesTowardZero(t *testing.T) {
	got, err := LlmCallParserInstance.Parse(NewParseSource(map[string]any{"max_tokens": 100.9}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.MaxTokens == nil || *got.MaxTokens != 100 {
		t.Errorf("MaxTokens = %v, want 100", got.MaxTokens)
	}
}

func TestLlmCallParser_Parse_NilSourceReturnsNonNilAllUnset(t *testing.T) {
	got, err := LlmCallParserInstance.Parse(nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got == nil {
		t.Fatal("expected non-nil LlmCall for nil source")
	}
	if got.Provider != "" || got.Temperature != nil || got.MaxTokens != nil || got.TopP != nil {
		t.Errorf("expected all-unset LlmCall, got %+v", got)
	}
}

func TestLlmCallParser_Parse_NilValueMapReturnsNonNilAllUnset(t *testing.T) {
	got, err := LlmCallParserInstance.Parse(NewParseSource(nil))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got == nil {
		t.Fatal("expected non-nil LlmCall for nil value map")
	}
	if got.Provider != "" || got.Temperature != nil {
		t.Errorf("expected all-unset LlmCall, got %+v", got)
	}
}

// TestLlmCallParser_Parse_SchemaExample parses the AI config schema's own example value, including
// the sections LlmCall does not model, which must be ignored rather than get in the way.
func TestLlmCallParser_Parse_SchemaExample(t *testing.T) {
	got, err := LlmCallParserInstance.Parse(NewParseSource(map[string]any{
		"provider": "anthropic",
		"model":    "claude-sonnet-5-5",
		"effort":   "medium",
		"prompt": map[string]any{
			"system":   "You are a helpful assistant.",
			"messages": []any{map[string]any{"role": "user", "content": "Hello"}},
		},
		"limits": map[string]any{
			"max_run_tokens":     60000.0,
			"max_session_tokens": 500000.0,
			"max_steps":          20.0,
			"max_spend_usd":      0.5,
			"fallback_response":  "I could not finish this within its limits. Try a narrower question.",
		},
		"guardrails": map[string]any{
			"blocked_response": "I can't help with that request.",
			"policies": map[string]any{
				"pii": map[string]any{"enabled": true, "applies_to": "both", "action": "redact"},
			},
		},
		"model_parameters":  map[string]any{"max_tokens": 4096.0, "temperature": 0.7, "stop_sequences": []any{"END"}},
		"tools":             map[string]any{"allowed": []any{"get_weather", "search_docs"}},
		"custom_properties": map[string]any{"owner_team": "support-ai"},
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got.Provider != "anthropic" || got.Model != "claude-sonnet-5-5" || got.Effort != "medium" {
		t.Errorf("unexpected top-level fields: %+v", got)
	}
	if got.SystemPrompt != "You are a helpful assistant." || got.UserPrompt != "Hello" {
		t.Errorf("unexpected prompt fields: system=%q user=%q", got.SystemPrompt, got.UserPrompt)
	}
	if got.Temperature == nil || *got.Temperature != 0.7 {
		t.Errorf("Temperature = %v, want 0.7", got.Temperature)
	}
	if got.MaxTokens == nil || *got.MaxTokens != 4096 {
		t.Errorf("MaxTokens = %v, want 4096 from model_parameters", got.MaxTokens)
	}
	if got.TopP != nil {
		t.Errorf("TopP = %v, want nil: the example does not set it", *got.TopP)
	}

	wantPrompt := &Prompt{
		System:   "You are a helpful assistant.",
		Messages: []Message{{Role: "user", Content: "Hello"}},
	}
	if !reflect.DeepEqual(got.Prompt, wantPrompt) {
		t.Errorf("Prompt = %+v, want %+v", got.Prompt, wantPrompt)
	}
	wantLimits := &Limits{
		MaxRunTokens:     intp(60000),
		MaxSessionTokens: intp(500000),
		MaxSteps:         intp(20),
		FallbackResponse: "I could not finish this within its limits. Try a narrower question.",
		Extra:            map[string]any{"max_spend_usd": 0.5},
	}
	if !reflect.DeepEqual(got.Limits, wantLimits) {
		t.Errorf("Limits = %+v, want %+v", got.Limits, wantLimits)
	}
	// Carried through as served, including the key the SDK does not interpret.
	wantParameters := map[string]any{"max_tokens": 4096, "temperature": 0.7, "stop_sequences": []any{"END"}}
	if !reflect.DeepEqual(got.ModelParameters, wantParameters) {
		t.Errorf("ModelParameters = %v, want %v", got.ModelParameters, wantParameters)
	}
	if got.Tools == nil || !reflect.DeepEqual(got.Tools.Allowed, []string{"get_weather", "search_docs"}) {
		t.Errorf("Tools = %+v, want the allowlist as served", got.Tools)
	}
	if !reflect.DeepEqual(got.CustomProperties, map[string]any{"owner_team": "support-ai"}) {
		t.Errorf("CustomProperties = %v", got.CustomProperties)
	}
	// "guardrails" is the one section the payload does not expose.
	if got.Limits.Extra["blocked_response"] != nil {
		t.Errorf("guardrails leaked into the payload: %v", got.Limits.Extra)
	}
}

// TestLlmCallParser_Parse_NeverFails pins the contract that no config value can make the built-in
// parser fail: every field of the schema is optional.
func TestLlmCallParser_Parse_NeverFails(t *testing.T) {
	values := []map[string]any{
		{},
		{"provider": nil, "model": nil, "effort": nil, "prompt": nil, "model_parameters": nil},
		{"provider": 1.0, "model": []any{}, "prompt": "not an object"},
		{"prompt": map[string]any{"messages": []any{nil, "x", map[string]any{"role": "ghost"}}}},
		{"model": "gpt-5"},
		{"guardrails": map[string]any{"policies": map[string]any{}}},
	}

	for _, value := range values {
		got, err := LlmCallParserInstance.Parse(NewParseSource(value))
		if err != nil {
			t.Errorf("Parse(%v) returned an error: %v", value, err)
		}
		if got == nil {
			t.Errorf("Parse(%v) returned a nil payload", value)
		}
	}
}

func TestLlmCallParser_ParseUntyped_ReturnsLlmCallPointer(t *testing.T) {
	got, err := LlmCallParserInstance.ParseUntyped(NewParseSource(map[string]any{
		"model":  "claude-sonnet-5-5",
		"prompt": map[string]any{"messages": []any{map[string]any{"role": "user", "content": "Hello"}}},
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	payload, ok := got.(*LlmCall)
	if !ok {
		t.Fatalf("ParseUntyped returned %T, want *LlmCall", got)
	}
	if payload.Model != "claude-sonnet-5-5" || payload.UserPrompt != "Hello" {
		t.Errorf("unexpected payload: %+v", payload)
	}
}

func TestLlmCallParser_ZeroValueBehavesLikeInstance(t *testing.T) {
	var zero LlmCallParser
	source := NewParseSource(map[string]any{"model": "gpt-4"})

	got, err := zero.Parse(source)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want, err := LlmCallParserInstance.Parse(source)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Model != want.Model {
		t.Errorf("zero-value LlmCallParser behaves differently: got %+v, want %+v", got, want)
	}
}
