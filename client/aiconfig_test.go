package client

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/splitio/go-configs-client/aiconfig"
	"github.com/splitio/go-configs-client/settings"
	"github.com/splitio/go-split-commons/v10/dtos"
	"github.com/splitio/go-split-commons/v10/engine/evaluator"
	"github.com/splitio/go-split-commons/v10/flagsets"
	"github.com/splitio/go-split-commons/v10/storage/inmemory/mutexmap"
	"github.com/splitio/go-toolkit/v5/logging"
)

func intp(v int) *int { return &v }

func aiTestTarget() *Target {
	return &Target{Key: Key{MatchingKey: "user-123"}}
}

func newAiTestClient(logger logging.LoggerInterface, mockEval *mockEvaluator) (*ConfigsClient, *mockImpressionManager) {
	mockImpManager := &mockImpressionManager{}
	client := createTestClient(true, nil, logger, mockEval)
	client.impressionManager = mockImpManager
	client.storages = sdkStorages{impressions: &mockImpressionStorage{}}
	return client, mockImpManager
}

func assertControl[T any](t *testing.T, cfg aiconfig.LlmCall, got AiConfig[T]) {
	t.Helper()
	_ = cfg
	if got == nil {
		t.Fatal("expected non-nil wrapper")
	}
	if got.Variant() != "control" {
		t.Errorf("Variant() = %q, want control", got.Variant())
	}
	if len(got.Value()) != 0 {
		t.Errorf("Value() = %v, want empty", got.Value())
	}
	if got.ParsedValue() != nil {
		t.Errorf("ParsedValue() = %v, want nil", got.ParsedValue())
	}
}

func assertNoImpressions(t *testing.T, mgr *mockImpressionManager) {
	t.Helper()
	if len(mgr.processedImpressions) != 0 {
		t.Errorf("expected no impressions, got %d", len(mgr.processedImpressions))
	}
}

func assertOneImpression(t *testing.T, mgr *mockImpressionManager, wantLabel string) *dtos.Impression {
	t.Helper()
	if len(mgr.processedImpressions) != 1 {
		t.Fatalf("expected 1 impression, got %d", len(mgr.processedImpressions))
	}
	imp := mgr.processedImpressions[0]
	if imp.Label != wantLabel {
		t.Errorf("Label = %q, want %q", imp.Label, wantLabel)
	}
	return imp
}

// ── Row 1-3: shared early exits ──────────────────────────────────────────────

func TestGetAiConfig_Destroyed(t *testing.T) {
	logger := logging.NewLogger(nil)
	client, mockImpManager := newAiTestClient(logger, &mockEvaluator{})
	client.status.Store(sdkStatusDestroyed)

	got := GetAiConfig[aiconfig.LlmCall](client, "ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)

	assertControl(t, aiconfig.LlmCall{}, got)
	assertNoImpressions(t, mockImpManager)
}

func TestGetAiConfig_NotReady(t *testing.T) {
	logger := logging.NewLogger(nil)
	mockImpManager := &mockImpressionManager{}
	client := createTestClient(false, nil, logger, &mockEvaluator{})
	client.impressionManager = mockImpManager
	client.storages = sdkStorages{impressions: &mockImpressionStorage{}}

	got := GetAiConfig[aiconfig.LlmCall](client, "ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)

	// Matching GetConfig, a not-ready call with a target key is tracked with the "not ready" label.
	assertControl(t, aiconfig.LlmCall{}, got)
	imp := assertOneImpression(t, mockImpManager, "not ready")
	if imp.EntityType != entityTypeAiConfig {
		t.Errorf("EntityType = %q, want %q", imp.EntityType, entityTypeAiConfig)
	}
}

func TestGetAiConfig_NotReadyWithoutTargetTracksNothing(t *testing.T) {
	logger := logging.NewLogger(nil)
	mockImpManager := &mockImpressionManager{}
	client := createTestClient(false, nil, logger, &mockEvaluator{})
	client.impressionManager = mockImpManager
	client.storages = sdkStorages{impressions: &mockImpressionStorage{}}

	got := GetAiConfig[aiconfig.LlmCall](client, "ai-config", aiconfig.LlmCallParserInstance, nil, nil)

	assertControl(t, aiconfig.LlmCall{}, got)
	assertNoImpressions(t, mockImpManager)
}

func TestGetAiConfig_BlankName(t *testing.T) {
	logger := logging.NewLogger(nil)
	for _, name := range []string{"", "   "} {
		client, mockImpManager := newAiTestClient(logger, &mockEvaluator{})

		got := GetAiConfig[aiconfig.LlmCall](client, name, aiconfig.LlmCallParserInstance, aiTestTarget(), nil)

		assertControl(t, aiconfig.LlmCall{}, got)
		assertNoImpressions(t, mockImpManager)
	}
}

// ── Row 4-5: Go-only guards ───────────────────────────────────────────────────

func TestGetAiConfig_NilParser(t *testing.T) {
	logger := logging.NewLogger(nil)
	mockEval := &mockEvaluator{result: &evaluator.Result{Treatment: "on", Label: "l", Type: "ai", Subtype: "llm_call"}}
	client, mockImpManager := newAiTestClient(logger, mockEval)

	got := GetAiConfig[aiconfig.LlmCall](client, "ai-config", nil, aiTestTarget(), nil)

	assertControl(t, aiconfig.LlmCall{}, got)
	assertNoImpressions(t, mockImpManager)
}

func TestGetAiConfig_NilClient(t *testing.T) {
	got := GetAiConfig[aiconfig.LlmCall](nil, "ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)

	assertControl(t, aiconfig.LlmCall{}, got)
}

// ── Row 6: definition not found ──────────────────────────────────────────────

func TestGetAiConfig_DefinitionNotFound(t *testing.T) {
	logger := logging.NewLogger(nil)
	client, mockImpManager := newAiTestClient(logger, &mockEvaluator{result: nil})

	got := GetAiConfig[aiconfig.LlmCall](client, "missing-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)

	assertControl(t, aiconfig.LlmCall{}, got)
	assertNoImpressions(t, mockImpManager)
}

// ── Row 7-8: type/subtype gate ───────────────────────────────────────────────

func TestGetAiConfig_StandardConfigTypeGate(t *testing.T) {
	logger := logging.NewLogger(nil)
	configStr := `{"color":"blue"}`
	mockEval := &mockEvaluator{result: &evaluator.Result{Treatment: "on", Label: "l", Config: &configStr}}
	client, mockImpManager := newAiTestClient(logger, mockEval)

	got := GetAiConfig[aiconfig.LlmCall](client, "standard-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)

	// The definition genuinely exists, so — unlike the early-exit failures — this still tracks an
	// impression: control treatment, "exception" label, entity type reflecting the real (standard)
	// definition type. Matches JavaScript's processAiEvaluation.
	assertControl(t, aiconfig.LlmCall{}, got)
	imp := assertOneImpression(t, mockImpManager, "exception")
	if imp.EntityType != entityTypeConfig {
		t.Errorf("EntityType = %q, want %q", imp.EntityType, entityTypeConfig)
	}
}

func TestGetAiConfig_UnsupportedSubtypeGate(t *testing.T) {
	logger := logging.NewLogger(nil)
	configStr := `{"provider":"openai"}`
	mockEval := &mockEvaluator{result: &evaluator.Result{Treatment: "on", Label: "l", Config: &configStr, Type: "ai", Subtype: "some-future-subtype"}}
	client, mockImpManager := newAiTestClient(logger, mockEval)

	got := GetAiConfig[aiconfig.LlmCall](client, "ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)

	// Unlike the standard-config case, the definition IS an AI config, so the entity type is
	// ai-config even though the unsupported subtype still downgrades to control/exception.
	assertControl(t, aiconfig.LlmCall{}, got)
	imp := assertOneImpression(t, mockImpManager, "exception")
	if imp.EntityType != entityTypeAiConfig {
		t.Errorf("EntityType = %q, want %q", imp.EntityType, entityTypeAiConfig)
	}
}

func TestGetAiConfig_EmptySubtypeTreatedAsLlmCall(t *testing.T) {
	logger := logging.NewLogger(nil)
	configStr := `{"provider":"openai","model":"gpt-4"}`
	mockEval := &mockEvaluator{result: &evaluator.Result{Treatment: "on", Label: "l", Config: &configStr, Type: "ai", Subtype: ""}}
	client, _ := newAiTestClient(logger, mockEval)

	got := GetAiConfig[aiconfig.LlmCall](client, "ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)

	if got.ParsedValue() == nil || got.ParsedValue().Model != "gpt-4" {
		t.Errorf("expected empty subtype treated as llm_call and resolved, got %+v", got.ParsedValue())
	}
}

// ── Row 9-10: no target ──────────────────────────────────────────────────────

func TestGetAiConfig_NoTargetResolves(t *testing.T) {
	logger := logging.NewLogger(nil)
	mockImpManager := &mockImpressionManager{}
	client := createTestClient(true, nil, logger, &mockEvaluator{})
	client.storages.impressions = &mockImpressionStorage{}

	storage := mutexmap.NewMMSplitStorage(flagsets.NewFlagSetFilter(nil))
	storage.Update([]dtos.SplitDTO{
		{
			Name:             "ai-config",
			Status:           "ACTIVE",
			DefaultTreatment: "on",
			Configurations:   map[string]string{"on": `{"provider":"openai","model":"gpt-4"}`},
			Type:             "ai",
			Subtype:          "llm_call",
		},
	}, nil, -1)
	client.storages.splits = storage
	client.impressionManager = mockImpManager

	got := GetAiConfig[aiconfig.LlmCall](client, "ai-config", aiconfig.LlmCallParserInstance, nil, nil)

	if got.Variant() != "on" {
		t.Errorf("Variant() = %q, want on", got.Variant())
	}
	if got.ParsedValue() == nil || got.ParsedValue().Model != "gpt-4" {
		t.Errorf("expected resolved payload, got %+v", got.ParsedValue())
	}
	assertNoImpressions(t, mockImpManager)
}

func TestGetAiConfig_NoTargetDefinitionMissing(t *testing.T) {
	logger := logging.NewLogger(nil)
	mockImpManager := &mockImpressionManager{}
	client := createTestClient(true, nil, logger, &mockEvaluator{})
	client.storages = sdkStorages{impressions: &mockImpressionStorage{}}
	client.impressionManager = mockImpManager

	got := GetAiConfig[aiconfig.LlmCall](client, "ai-config", aiconfig.LlmCallParserInstance, nil, nil)

	assertControl(t, aiconfig.LlmCall{}, got)
	assertNoImpressions(t, mockImpManager)
}

// ── Row 11: control treatment ────────────────────────────────────────────────

func TestGetAiConfig_ControlTreatmentRealLabel(t *testing.T) {
	logger := logging.NewLogger(nil)
	mockEval := &mockEvaluator{result: &evaluator.Result{
		Treatment: evaluator.Control, Label: "targeting rule 1", Type: "ai", Subtype: "llm_call",
	}}
	client, mockImpManager := newAiTestClient(logger, mockEval)

	got := GetAiConfig[aiconfig.LlmCall](client, "ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)

	assertControl(t, aiconfig.LlmCall{}, got)
	imp := assertOneImpression(t, mockImpManager, "targeting rule 1")
	if imp.EntityType != entityTypeAiConfig {
		t.Errorf("EntityType = %q, want %q", imp.EntityType, entityTypeAiConfig)
	}
}

// ── Row 12-13: resolved, parser succeeds / returns nil payload ──────────────

func TestGetAiConfig_ResolvedParserReturnsPayload(t *testing.T) {
	logger := logging.NewLogger(nil)
	configStr := `{"provider":"some-provider","model":"m","system_prompt":"You are a helpful assistant","user_prompt":"hi","temperature":0.5,"max_tokens":10,"top_p":0.9}`
	mockEval := &mockEvaluator{result: &evaluator.Result{
		Treatment: "on", Label: "default rule", Config: &configStr, Type: "ai", Subtype: "llm_call",
	}}
	client, mockImpManager := newAiTestClient(logger, mockEval)

	got := GetAiConfig[aiconfig.LlmCall](client, "ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)

	if got.ParsedValue() == nil {
		t.Fatal("expected non-nil ParsedValue")
	}
	if got.ParsedValue().Model != "m" || got.ParsedValue().SystemPrompt != "You are a helpful assistant" || got.ParsedValue().UserPrompt != "hi" {
		t.Errorf("unexpected fields: %+v", got.ParsedValue())
	}
	assertOneImpression(t, mockImpManager, "default rule")
}

func TestGetAiConfig_ResolvedParserReturnsNilPayloadKeepsRealLabel(t *testing.T) {
	logger := logging.NewLogger(nil)
	configStr := `{"provider":"anthropic"}`
	mockEval := &mockEvaluator{result: &evaluator.Result{
		Treatment: "on", Label: "default rule", Config: &configStr, Type: "ai", Subtype: "llm_call",
	}}
	client, mockImpManager := newAiTestClient(logger, mockEval)

	nilParser := aiconfig.ParserFunc[aiconfig.LlmCall](func(aiconfig.ParseSource) (*aiconfig.LlmCall, error) {
		return nil, nil
	})

	got := GetAiConfig[aiconfig.LlmCall](client, "ai-config", nilParser, aiTestTarget(), nil)

	if got.ParsedValue() != nil {
		t.Errorf("ParsedValue() = %v, want nil", got.ParsedValue())
	}
	assertOneImpression(t, mockImpManager, "default rule")
}

// ── Row 14-15: parser error / panic ──────────────────────────────────────────

func TestGetAiConfig_ParserReturnsError(t *testing.T) {
	logger := logging.NewLogger(nil)
	configStr := `{"provider":"openai"}`
	mockEval := &mockEvaluator{result: &evaluator.Result{
		Treatment: "on", Label: "l", Config: &configStr, Type: "ai", Subtype: "llm_call",
	}}
	client, mockImpManager := newAiTestClient(logger, mockEval)

	erroringParser := aiconfig.ParserFunc[aiconfig.LlmCall](func(aiconfig.ParseSource) (*aiconfig.LlmCall, error) {
		return nil, errors.New("boom")
	})

	got := GetAiConfig[aiconfig.LlmCall](client, "ai-config", erroringParser, aiTestTarget(), nil)

	if got.ParsedValue() != nil {
		t.Errorf("ParsedValue() = %v, want nil", got.ParsedValue())
	}
	assertOneImpression(t, mockImpManager, "l")
}

// TestGetAiConfig_ParsesSchemaWireFormat runs a config value through the real JSON decoding path,
// so the built-in parser is exercised against the numeric types encoding/json actually produces.
func TestGetAiConfig_ParsesSchemaWireFormat(t *testing.T) {
	logger := logging.NewLogger(nil)
	configStr := `{
		"provider": "anthropic",
		"model": "claude-sonnet-5-5",
		"effort": "medium",
		"prompt": {
			"system": "You are a helpful assistant.",
			"messages": [
				{"role": "user", "content": "Hello"},
				{"role": "assistant", "content": "Hi, how can I help?"},
				{"role": "user", "content": "Summarize this"}
			]
		},
		"limits": {"max_run_tokens": 60000, "fallback_response": "try a narrower question"},
		"guardrails": {"blocked_response": "I can't help with that.", "policies": {"pii": {"enabled": true, "applies_to": "both", "action": "redact"}}},
		"model_parameters": {"max_tokens": 4096, "temperature": 0.7, "top_p": 0.4, "stop_sequences": ["END"]},
		"tools": {"allowed": ["get_weather"]},
		"custom_properties": {"owner_team": "support-ai"}
	}`
	mockEval := &mockEvaluator{result: &evaluator.Result{
		Treatment: "on", Label: "default rule", Config: &configStr, Type: "ai", Subtype: "llm_call",
	}}
	client, _ := newAiTestClient(logger, mockEval)

	got := GetAiConfig(client, "ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)

	parsed := got.ParsedValue()
	if parsed == nil {
		t.Fatal("ParsedValue() = nil, want a payload")
	}
	if parsed.Provider != "anthropic" || parsed.Model != "claude-sonnet-5-5" || parsed.Effort != "medium" {
		t.Errorf("unexpected top-level fields: %+v", parsed)
	}
	if parsed.SystemPrompt != "You are a helpful assistant." {
		t.Errorf("SystemPrompt = %q", parsed.SystemPrompt)
	}
	if parsed.UserPrompt != "Summarize this" {
		t.Errorf("UserPrompt = %q, want the latest user message", parsed.UserPrompt)
	}
	if parsed.Temperature == nil || *parsed.Temperature != 0.7 {
		t.Errorf("Temperature = %v, want 0.7", parsed.Temperature)
	}
	if parsed.TopP == nil || *parsed.TopP != 0.4 {
		t.Errorf("TopP = %v, want 0.4", parsed.TopP)
	}
	if parsed.MaxTokens == nil || *parsed.MaxTokens != 4096 {
		t.Errorf("MaxTokens = %v, want 4096", parsed.MaxTokens)
	}

	// The current schema's own sections, through the same decoding path.
	wantPrompt := &aiconfig.Prompt{
		System: "You are a helpful assistant.",
		Messages: []aiconfig.Message{
			{Role: "user", Content: "Hello"},
			{Role: "assistant", Content: "Hi, how can I help?"},
			{Role: "user", Content: "Summarize this"},
		},
	}
	if !reflect.DeepEqual(parsed.Prompt, wantPrompt) {
		t.Errorf("Prompt = %+v, want %+v", parsed.Prompt, wantPrompt)
	}
	wantLimits := &aiconfig.Limits{MaxRunTokens: intp(60000), FallbackResponse: "try a narrower question"}
	if !reflect.DeepEqual(parsed.Limits, wantLimits) {
		t.Errorf("Limits = %+v, want %+v", parsed.Limits, wantLimits)
	}
	wantParameters := map[string]any{"max_tokens": 4096, "temperature": 0.7, "top_p": 0.4, "stop_sequences": []any{"END"}}
	if !reflect.DeepEqual(parsed.ModelParameters, wantParameters) {
		t.Errorf("ModelParameters = %v, want %v", parsed.ModelParameters, wantParameters)
	}
	if parsed.Tools == nil || !reflect.DeepEqual(parsed.Tools.Allowed, []string{"get_weather"}) {
		t.Errorf("Tools = %+v, want the allowlist", parsed.Tools)
	}
	if !reflect.DeepEqual(parsed.CustomProperties, map[string]any{"owner_team": "support-ai"}) {
		t.Errorf("CustomProperties = %v", parsed.CustomProperties)
	}

	// "guardrails" is not exposed on the payload, and every section stays reachable through the
	// raw value regardless.
	guardrails, ok := got.Value()["guardrails"].(map[string]interface{})
	if !ok {
		t.Fatalf("guardrails missing from Value(): %v", got.Value())
	}
	if guardrails["blocked_response"] != "I can't help with that." {
		t.Errorf("unexpected guardrails in Value(): %v", guardrails)
	}
	if _, ok := got.Value()["limits"]; !ok {
		t.Error("limits missing from Value()")
	}
	if _, ok := got.Value()["tools"]; !ok {
		t.Error("tools missing from Value()")
	}
	if _, ok := got.Value()["custom_properties"]; !ok {
		t.Error("custom_properties missing from Value()")
	}
}

// assertLogged fails unless some logged message contains every one of substrings. It uses the
// capturingLogger defined in configupdate_test.go.
func assertLogged(t *testing.T, logger *capturingLogger, substrings ...string) {
	t.Helper()
	for _, message := range logger.messages {
		matched := true
		for _, substring := range substrings {
			if !strings.Contains(message, substring) {
				matched = false
				break
			}
		}
		if matched {
			return
		}
	}
	t.Errorf("expected a log message containing %v, got %v", substrings, logger.messages)
}

func TestGetAiConfig_ParserErrorIsLogged(t *testing.T) {
	logger := &capturingLogger{}
	configStr := `{"provider":"openai"}`
	mockEval := &mockEvaluator{result: &evaluator.Result{
		Treatment: "on", Label: "l", Config: &configStr, Type: "ai", Subtype: "llm_call",
	}}
	client, _ := newAiTestClient(logger, mockEval)

	erroringParser := aiconfig.ParserFunc[aiconfig.LlmCall](func(aiconfig.ParseSource) (*aiconfig.LlmCall, error) {
		return nil, errors.New("boom")
	})

	GetAiConfig[aiconfig.LlmCall](client, "ai-config", erroringParser, aiTestTarget(), nil)

	assertLogged(t, logger, "ai-config", "boom")
}

func TestGetAiConfig_ParserPanicIsLogged(t *testing.T) {
	logger := &capturingLogger{}
	configStr := `{"provider":"openai"}`
	mockEval := &mockEvaluator{result: &evaluator.Result{
		Treatment: "on", Label: "l", Config: &configStr, Type: "ai", Subtype: "llm_call",
	}}
	client, _ := newAiTestClient(logger, mockEval)

	panickingParser := aiconfig.ParserFunc[aiconfig.LlmCall](func(aiconfig.ParseSource) (*aiconfig.LlmCall, error) {
		panic("boom")
	})

	GetAiConfig[aiconfig.LlmCall](client, "ai-config", panickingParser, aiTestTarget(), nil)

	assertLogged(t, logger, "ai-config", "panicked", "boom")
}

// TestGetAiConfig_ParserErrorDiscardsItsPayload pins that an error wins over any payload returned
// with it, matching the Parser contract: a failed parse has no payload.
func TestGetAiConfig_ParserErrorDiscardsItsPayload(t *testing.T) {
	logger := logging.NewLogger(nil)
	configStr := `{"provider":"openai"}`
	mockEval := &mockEvaluator{result: &evaluator.Result{
		Treatment: "on", Label: "l", Config: &configStr, Type: "ai", Subtype: "llm_call",
	}}
	client, mockImpManager := newAiTestClient(logger, mockEval)

	partialParser := aiconfig.ParserFunc[aiconfig.LlmCall](func(aiconfig.ParseSource) (*aiconfig.LlmCall, error) {
		return &aiconfig.LlmCall{Model: "half-parsed"}, errors.New("boom")
	})

	got := GetAiConfig[aiconfig.LlmCall](client, "ai-config", partialParser, aiTestTarget(), nil)

	if got.ParsedValue() != nil {
		t.Errorf("ParsedValue() = %+v, want nil", got.ParsedValue())
	}
	assertOneImpression(t, mockImpManager, "l")
}

func TestGetAiConfig_ParserPanics(t *testing.T) {
	logger := logging.NewLogger(nil)
	configStr := `{"provider":"openai"}`
	mockEval := &mockEvaluator{result: &evaluator.Result{
		Treatment: "on", Label: "l", Config: &configStr, Type: "ai", Subtype: "llm_call",
	}}
	client, mockImpManager := newAiTestClient(logger, mockEval)

	panickingParser := aiconfig.ParserFunc[aiconfig.LlmCall](func(aiconfig.ParseSource) (*aiconfig.LlmCall, error) {
		panic("boom")
	})

	got := GetAiConfig[aiconfig.LlmCall](client, "ai-config", panickingParser, aiTestTarget(), nil)

	if got.ParsedValue() != nil {
		t.Errorf("ParsedValue() = %v, want nil", got.ParsedValue())
	}
	assertOneImpression(t, mockImpManager, "l")
}

// ── Custom, non-LlmCall parser type ──────────────────────────────────────────

type AnthropicCall struct {
	TopK int
}

func TestGetAiConfig_CustomParserNonLlmCallType(t *testing.T) {
	logger := logging.NewLogger(nil)
	configStr := `{"provider":"anthropic","top_k":0}`
	mockEval := &mockEvaluator{result: &evaluator.Result{
		Treatment: "on", Label: "l", Config: &configStr, Type: "ai", Subtype: "llm_call",
	}}
	client, _ := newAiTestClient(logger, mockEval)

	customParser := aiconfig.ParserFunc[AnthropicCall](func(source aiconfig.ParseSource) (*AnthropicCall, error) {
		return &AnthropicCall{TopK: 0}, nil
	})

	got := GetAiConfig[AnthropicCall](client, "ai-config", customParser, aiTestTarget(), nil)

	if got.ParsedValue() == nil {
		t.Fatal("expected non-nil ParsedValue even though TopK is the zero value")
	}
	if got.ParsedValue().TopK != 0 {
		t.Errorf("TopK = %d, want 0", got.ParsedValue().TopK)
	}
}

// ── Value() parity with GetConfig ────────────────────────────────────────────

func TestGetAiConfig_ValueMatchesGetConfig(t *testing.T) {
	logger := logging.NewLogger(nil)
	configStr := `{"provider":"openai","model":"gpt-4","max_tokens":100,"custom_field":"x"}`
	mockEval := &mockEvaluator{result: &evaluator.Result{
		Treatment: "on", Label: "l", Config: &configStr, Type: "ai", Subtype: "llm_call",
	}}
	client, _ := newAiTestClient(logger, mockEval)

	aiCfg := GetAiConfig[aiconfig.LlmCall](client, "ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)
	stdCfg := client.GetConfig("ai-config", aiTestTarget(), nil)

	if aiCfg.Value()["custom_field"] != stdCfg.Value()["custom_field"] {
		t.Errorf("custom_field mismatch: ai=%v std=%v", aiCfg.Value()["custom_field"], stdCfg.Value()["custom_field"])
	}
	if aiCfg.Value()["max_tokens"] != stdCfg.Value()["max_tokens"] {
		t.Errorf("max_tokens mismatch in Value(): ai=%v (%T) std=%v (%T)",
			aiCfg.Value()["max_tokens"], aiCfg.Value()["max_tokens"], stdCfg.Value()["max_tokens"], stdCfg.Value()["max_tokens"])
	}
	if aiCfg.ParsedValue() == nil || aiCfg.ParsedValue().MaxTokens == nil || *aiCfg.ParsedValue().MaxTokens != 100 {
		t.Errorf("ParsedValue().MaxTokens = %v, want int 100", aiCfg.ParsedValue())
	}
	if v, ok := aiCfg.Value()["max_tokens"].(float64); !ok || v != 100 {
		t.Errorf("Value()[max_tokens] = %v (%T), want float64 100", aiCfg.Value()["max_tokens"], aiCfg.Value()["max_tokens"])
	}
}

// ── Impression entity type ("et") ───────────────────────────────────────────

func TestImpressionEntityType(t *testing.T) {
	logger := logging.NewLogger(nil)
	aiConfigStr := `{"provider":"openai","model":"gpt-4"}`
	stdConfigStr := `{"color":"blue"}`

	aiResult := func(treatment string) *evaluator.Result {
		return &evaluator.Result{Treatment: treatment, Label: "default rule", Config: &aiConfigStr, Type: "ai", Subtype: "llm_call"}
	}
	stdResult := func(treatment string) *evaluator.Result {
		return &evaluator.Result{Treatment: treatment, Label: "default rule", Config: &stdConfigStr}
	}

	cases := []struct {
		name           string
		result         *evaluator.Result
		call           func(*ConfigsClient)
		wantImpression bool
		wantEntityType string
	}{
		{
			name:   "GetAiConfig, non-control",
			result: aiResult("on"),
			call: func(c *ConfigsClient) {
				GetAiConfig[aiconfig.LlmCall](c, "ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)
			},
			wantImpression: true,
			wantEntityType: entityTypeAiConfig,
		},
		{
			name:   "GetAiConfig, control",
			result: aiResult(evaluator.Control),
			call: func(c *ConfigsClient) {
				GetAiConfig[aiconfig.LlmCall](c, "ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)
			},
			wantImpression: true,
			wantEntityType: entityTypeAiConfig,
		},
		{
			name:           "GetConfig on standard config",
			result:         stdResult("on"),
			call:           func(c *ConfigsClient) { c.GetConfig("standard-config", aiTestTarget(), nil) },
			wantImpression: true,
			wantEntityType: entityTypeConfig,
		},
		{
			name:           "GetConfig on standard config, control",
			result:         stdResult(evaluator.Control),
			call:           func(c *ConfigsClient) { c.GetConfig("standard-config", aiTestTarget(), nil) },
			wantImpression: true,
			wantEntityType: entityTypeConfig,
		},
		{
			// A standard config requested through GetAiConfig is rejected by the type gate and
			// downgraded to control/exception, but since the definition genuinely exists, the
			// evaluation is still tracked — with the entity type reflecting the real (standard)
			// definition type. Matches JavaScript's processAiEvaluation.
			name:   "GetAiConfig on standard config",
			result: stdResult("on"),
			call: func(c *ConfigsClient) {
				GetAiConfig[aiconfig.LlmCall](c, "standard-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)
			},
			wantImpression: true,
			wantEntityType: entityTypeConfig,
		},
		{
			// Conversely, GetConfig on an AI-typed definition reports et: "ai-config": the entity
			// type follows the definition, not the method used to read it.
			name:           "GetConfig on AI config",
			result:         aiResult("on"),
			call:           func(c *ConfigsClient) { c.GetConfig("ai-config", aiTestTarget(), nil) },
			wantImpression: true,
			wantEntityType: entityTypeAiConfig,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, mockImpManager := newAiTestClient(logger, &mockEvaluator{result: tc.result})

			tc.call(client)

			if !tc.wantImpression {
				assertNoImpressions(t, mockImpManager)
				return
			}
			if len(mockImpManager.processedImpressions) != 1 {
				t.Fatalf("expected 1 impression, got %d", len(mockImpManager.processedImpressions))
			}
			if got := mockImpManager.processedImpressions[0].EntityType; got != tc.wantEntityType {
				t.Errorf("EntityType = %q, want %q", got, tc.wantEntityType)
			}
		})
	}
}

// ── Fallback configs ─────────────────────────────────────────────────────────

const fallbackLlmCallValue = `{"provider":"openai","model":"fallback-model"}`

func aiFallbackSettings(byName map[string]settings.FallbackConfig, global *settings.FallbackConfig) *settings.ConfigsClientSettings {
	return &settings.ConfigsClientSettings{
		Advanced: settings.AdvancedConfig{
			FallbackConfigs: &settings.FallbackConfigs{ByName: byName, Global: global},
		},
	}
}

func llmCallFallback() settings.FallbackConfig {
	return settings.FallbackConfig{Variant: "fallback_variant", Value: map[string]interface{}{"provider": "openai", "model": "fallback-model"}}
}

func newAiFallbackTestClient(ready bool, cfg *settings.ConfigsClientSettings, mockEval *mockEvaluator) (*ConfigsClient, *mockImpressionManager) {
	mockImpManager := &mockImpressionManager{}
	client := createTestClient(ready, cfg, logging.NewLogger(nil), mockEval)
	client.impressionManager = mockImpManager
	client.storages = sdkStorages{impressions: &mockImpressionStorage{}}
	return client, mockImpManager
}

func assertFallback(t *testing.T, got AiConfig[aiconfig.LlmCall], wantVariant string) {
	t.Helper()
	if got.Variant() != wantVariant {
		t.Errorf("Variant() = %q, want %q", got.Variant(), wantVariant)
	}
	if got.Value()["model"] != "fallback-model" {
		t.Errorf("Value() = %v, want the fallback value", got.Value())
	}
	if got.ParsedValue() == nil || got.ParsedValue().Model != "fallback-model" {
		t.Errorf("ParsedValue() = %+v, want the parsed fallback value", got.ParsedValue())
	}
}

func TestGetAiConfig_FallbackOnEarlyExits(t *testing.T) {
	byName := map[string]settings.FallbackConfig{"ai-config": llmCallFallback()}

	tests := []struct {
		name   string
		ready  bool
		mutate func(*ConfigsClient)
		target *Target
	}{
		{name: "destroyed", ready: true, mutate: func(c *ConfigsClient) { c.status.Store(sdkStatusDestroyed) }, target: aiTestTarget()},
		{name: "empty matching key", ready: true, target: &Target{}},
		{name: "definition not found", ready: true, target: aiTestTarget()},
		{name: "no target, definition missing", ready: true, target: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, mockImpManager := newAiFallbackTestClient(tt.ready, aiFallbackSettings(byName, nil), &mockEvaluator{result: nil})
			if tt.mutate != nil {
				tt.mutate(client)
			}

			got := GetAiConfig(client, "ai-config", aiconfig.LlmCallParserInstance, tt.target, nil)

			assertFallback(t, got, "fallback_variant")
			assertNoImpressions(t, mockImpManager)
		})
	}
}

func TestGetAiConfig_FallbackOnBlankName(t *testing.T) {
	global := llmCallFallback()
	client, mockImpManager := newAiFallbackTestClient(true, aiFallbackSettings(nil, &global), &mockEvaluator{})

	got := GetAiConfig(client, "  ", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)

	assertFallback(t, got, "fallback_variant")
	assertNoImpressions(t, mockImpManager)
}

func TestGetAiConfig_FallbackOnEvaluatorDefinitionNotFound(t *testing.T) {
	// The evaluator resolves the fallback itself for a missing definition; GetAiConfig must still
	// return it untracked, without the "definition not found" label being treated as a mismatch.
	fallbackValue := fallbackLlmCallValue
	mockEval := &mockEvaluator{result: &evaluator.Result{
		Treatment: "fallback_variant", Label: "fallback - definition not found", Config: &fallbackValue,
	}}
	client, mockImpManager := newAiFallbackTestClient(true, aiFallbackSettings(map[string]settings.FallbackConfig{"ai-config": llmCallFallback()}, nil), mockEval)

	got := GetAiConfig(client, "ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)

	assertFallback(t, got, "fallback_variant")
	assertNoImpressions(t, mockImpManager)
}

func TestGetAiConfig_FallbackOnNotReadyTracksImpression(t *testing.T) {
	client, mockImpManager := newAiFallbackTestClient(false, aiFallbackSettings(map[string]settings.FallbackConfig{"ai-config": llmCallFallback()}, nil), &mockEvaluator{})

	got := GetAiConfig(client, "ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)

	assertFallback(t, got, "fallback_variant")
	imp := assertOneImpression(t, mockImpManager, "fallback - not ready")
	if imp.Treatment != "fallback_variant" {
		t.Errorf("Treatment = %q, want fallback_variant", imp.Treatment)
	}
	if imp.EntityType != entityTypeAiConfig {
		t.Errorf("EntityType = %q, want %q", imp.EntityType, entityTypeAiConfig)
	}
}

func TestGetAiConfig_FallbackOnControlEvaluation(t *testing.T) {
	mockEval := &mockEvaluator{result: &evaluator.Result{
		Treatment: evaluator.Control, Label: "targeting rule 1", Type: "ai", Subtype: "llm_call",
	}}
	client, mockImpManager := newAiFallbackTestClient(true, aiFallbackSettings(map[string]settings.FallbackConfig{"ai-config": llmCallFallback()}, nil), mockEval)

	got := GetAiConfig(client, "ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)

	assertFallback(t, got, "fallback_variant")
	imp := assertOneImpression(t, mockImpManager, "fallback - targeting rule 1")
	if imp.Treatment != "fallback_variant" {
		t.Errorf("Treatment = %q, want fallback_variant", imp.Treatment)
	}
}

func TestGetAiConfig_FallbackAlreadyResolvedByEvaluatorIsNotPrefixedTwice(t *testing.T) {
	// A fallback whose variant is literally "control" comes back from the evaluator still as
	// control, but with the prefixed label and the fallback's config.
	fallbackValue := fallbackLlmCallValue
	mockEval := &mockEvaluator{result: &evaluator.Result{
		Treatment: evaluator.Control, Label: "fallback - targeting rule 1", Config: &fallbackValue, Type: "ai", Subtype: "llm_call",
	}}
	fallback := settings.FallbackConfig{Variant: "control", Value: map[string]interface{}{"provider": "openai", "model": "fallback-model"}}
	client, mockImpManager := newAiFallbackTestClient(true, aiFallbackSettings(map[string]settings.FallbackConfig{"ai-config": fallback}, nil), mockEval)

	got := GetAiConfig(client, "ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)

	if got.Variant() != "control" || got.ParsedValue() != nil {
		t.Errorf("got Variant() = %q, ParsedValue() = %+v; want control with no parsed payload", got.Variant(), got.ParsedValue())
	}
	assertOneImpression(t, mockImpManager, "fallback - targeting rule 1")
}

func TestGetAiConfig_FallbackOnTypeMismatch(t *testing.T) {
	configStr := `{"color":"blue"}`
	mockEval := &mockEvaluator{result: &evaluator.Result{Treatment: "on", Label: "l", Config: &configStr}}
	client, mockImpManager := newAiFallbackTestClient(true, aiFallbackSettings(map[string]settings.FallbackConfig{"standard-config": llmCallFallback()}, nil), mockEval)

	got := GetAiConfig(client, "standard-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)

	assertFallback(t, got, "fallback_variant")
	imp := assertOneImpression(t, mockImpManager, "fallback - exception")
	if imp.EntityType != entityTypeConfig {
		t.Errorf("EntityType = %q, want %q", imp.EntityType, entityTypeConfig)
	}
}

func TestGetAiConfig_FallbackOnTypeMismatchWithoutTarget(t *testing.T) {
	client, mockImpManager := newAiFallbackTestClient(true, aiFallbackSettings(map[string]settings.FallbackConfig{"standard-config": llmCallFallback()}, nil), &mockEvaluator{})
	storage := mutexmap.NewMMSplitStorage(flagsets.NewFlagSetFilter(nil))
	storage.Update([]dtos.SplitDTO{
		{Name: "standard-config", Status: "ACTIVE", DefaultTreatment: "on", Configurations: map[string]string{"on": `{"color":"blue"}`}},
	}, nil, -1)
	client.storages.splits = storage

	got := GetAiConfig(client, "standard-config", aiconfig.LlmCallParserInstance, nil, nil)

	assertFallback(t, got, "fallback_variant")
	assertNoImpressions(t, mockImpManager)
}

func TestGetAiConfig_GlobalFallback(t *testing.T) {
	global := llmCallFallback()
	client, _ := newAiFallbackTestClient(true, aiFallbackSettings(nil, &global), &mockEvaluator{result: nil})

	got := GetAiConfig(client, "any-ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)

	assertFallback(t, got, "fallback_variant")
}

func TestGetAiConfig_ByNameFallbackTakesPrecedenceOverGlobal(t *testing.T) {
	global := settings.FallbackConfig{Variant: "global_variant", Value: map[string]interface{}{"model": "global-model"}}
	client, _ := newAiFallbackTestClient(true, aiFallbackSettings(map[string]settings.FallbackConfig{"ai-config": llmCallFallback()}, &global), &mockEvaluator{result: nil})

	got := GetAiConfig(client, "ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)

	assertFallback(t, got, "fallback_variant")
}

func TestGetAiConfig_FallbackParserErrorKeepsVariant(t *testing.T) {
	client, _ := newAiFallbackTestClient(true, aiFallbackSettings(map[string]settings.FallbackConfig{"ai-config": llmCallFallback()}, nil), &mockEvaluator{result: nil})
	failingParser := aiconfig.ParserFunc[aiconfig.LlmCall](func(aiconfig.ParseSource) (*aiconfig.LlmCall, error) {
		return nil, errors.New("boom")
	})

	got := GetAiConfig(client, "ai-config", failingParser, aiTestTarget(), nil)

	if got.Variant() != "fallback_variant" || got.Value()["model"] != "fallback-model" {
		t.Errorf("got Variant() = %q, Value() = %v; want the fallback variant and value", got.Variant(), got.Value())
	}
	if got.ParsedValue() != nil {
		t.Errorf("ParsedValue() = %+v, want nil", got.ParsedValue())
	}
}

func TestGetAiConfig_NilParserIgnoresFallback(t *testing.T) {
	client, mockImpManager := newAiFallbackTestClient(true, aiFallbackSettings(map[string]settings.FallbackConfig{"ai-config": llmCallFallback()}, nil), &mockEvaluator{result: nil})

	got := GetAiConfig[aiconfig.LlmCall](client, "ai-config", nil, aiTestTarget(), nil)

	assertControl(t, aiconfig.LlmCall{}, got)
	assertNoImpressions(t, mockImpManager)
}
