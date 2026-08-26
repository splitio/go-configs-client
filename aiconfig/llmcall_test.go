package aiconfig

import "testing"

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
