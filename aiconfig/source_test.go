package aiconfig

import (
	"reflect"
	"testing"
)

func TestFromConfigValue_BindsKnownFieldsIncludingSnakeCaseMapping(t *testing.T) {
	raw := fromConfigValue(map[string]any{
		"provider": "openai", "model": "gpt-4", "system_prompt": "You are a helpful assistant", "user_prompt": "hi",
		"temperature": 0.5, "max_tokens": 100.0, "top_p": 0.9,
	})

	if raw.provider != "openai" {
		t.Errorf("provider = %q, want openai", raw.provider)
	}
	if raw.model != "gpt-4" {
		t.Errorf("model = %q, want gpt-4", raw.model)
	}
	if raw.systemPrompt != "You are a helpful assistant" {
		t.Errorf("systemPrompt = %q, want 'You are a helpful assistant'", raw.systemPrompt)
	}
	if raw.userPrompt != "hi" {
		t.Errorf("userPrompt = %q, want hi", raw.userPrompt)
	}
	if raw.temperature == nil || *raw.temperature != 0.5 {
		t.Errorf("temperature = %v, want 0.5", raw.temperature)
	}
	if raw.maxTokens == nil || *raw.maxTokens != 100 {
		t.Errorf("maxTokens = %v, want 100", raw.maxTokens)
	}
	if raw.topP == nil || *raw.topP != 0.9 {
		t.Errorf("topP = %v, want 0.9", raw.topP)
	}
}

func TestFromConfigValue_TemperatureAndTopPAreFloat64(t *testing.T) {
	raw := fromConfigValue(map[string]any{"temperature": 0.7, "top_p": 0.3})

	if reflect.TypeOf(*raw.temperature).Kind() != reflect.Float64 {
		t.Errorf("temperature is not float64: %T", *raw.temperature)
	}
	if reflect.TypeOf(*raw.topP).Kind() != reflect.Float64 {
		t.Errorf("topP is not float64: %T", *raw.topP)
	}
}

func TestFromConfigValue_MaxTokensCoercedFromJSONFloat(t *testing.T) {
	raw := fromConfigValue(map[string]any{"max_tokens": 512.0})

	if raw.maxTokens == nil || *raw.maxTokens != 512 {
		t.Errorf("maxTokens = %v, want 512", raw.maxTokens)
	}
}

func TestFromConfigValue_MaxTokensTruncatesTowardZero(t *testing.T) {
	raw := fromConfigValue(map[string]any{"max_tokens": 100.9})

	if raw.maxTokens == nil || *raw.maxTokens != 100 {
		t.Errorf("maxTokens = %v, want 100 (truncated toward zero)", raw.maxTokens)
	}
}

func TestFromConfigValue_AllFieldsAbsent(t *testing.T) {
	raw := fromConfigValue(map[string]any{})

	if raw.provider != "" || raw.model != "" || raw.systemPrompt != "" || raw.userPrompt != "" {
		t.Errorf("expected empty strings, got provider=%q model=%q systemPrompt=%q userPrompt=%q", raw.provider, raw.model, raw.systemPrompt, raw.userPrompt)
	}
	if raw.temperature != nil || raw.maxTokens != nil || raw.topP != nil {
		t.Error("expected all numeric fields nil")
	}
}

func TestFromConfigValue_NilValueTreatedAsEmpty(t *testing.T) {
	raw := fromConfigValue(nil)

	if raw.provider != "" || raw.model != "" || raw.systemPrompt != "" || raw.userPrompt != "" {
		t.Error("expected all string fields empty")
	}
	if raw.temperature != nil || raw.maxTokens != nil || raw.topP != nil {
		t.Error("expected all numeric fields nil")
	}
}

func TestFromConfigValue_MalformedMaxTokensNullsOnlyMaxTokens(t *testing.T) {
	raw := fromConfigValue(map[string]any{"max_tokens": "abc", "temperature": 0.5})

	if raw.maxTokens != nil {
		t.Errorf("maxTokens = %v, want nil", *raw.maxTokens)
	}
	if raw.temperature == nil || *raw.temperature != 0.5 {
		t.Errorf("temperature = %v, want 0.5 (sibling should be unaffected)", raw.temperature)
	}
}

func TestFromConfigValue_NonNumericStringsNullOnlyTheirField(t *testing.T) {
	raw := fromConfigValue(map[string]any{"max_tokens": "100", "temperature": "0.5", "provider": "openai"})

	if raw.maxTokens != nil {
		t.Errorf("maxTokens = %v, want nil", *raw.maxTokens)
	}
	if raw.temperature != nil {
		t.Errorf("temperature = %v, want nil", *raw.temperature)
	}
	if raw.provider != "openai" {
		t.Errorf("provider = %q, want openai", raw.provider)
	}
}

func TestFromConfigValue_MalformedTemperatureAsMapNullsOnlyTemperature(t *testing.T) {
	raw := fromConfigValue(map[string]any{
		"temperature": map[string]any{"bad": "shape"},
		"max_tokens":  42.0,
	})

	if raw.temperature != nil {
		t.Errorf("temperature = %v, want nil", *raw.temperature)
	}
	if raw.maxTokens == nil || *raw.maxTokens != 42 {
		t.Errorf("maxTokens = %v, want 42", raw.maxTokens)
	}
}
