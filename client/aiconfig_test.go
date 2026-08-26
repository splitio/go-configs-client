package client

import (
	"errors"
	"testing"

	"github.com/splitio/go-configs-client/aiconfig"
	"github.com/splitio/go-configs-client/settings"
	"github.com/splitio/go-split-commons/v10/dtos"
	"github.com/splitio/go-split-commons/v10/engine/evaluator"
	"github.com/splitio/go-split-commons/v10/flagsets"
	"github.com/splitio/go-split-commons/v10/storage/inmemory/mutexmap"
	"github.com/splitio/go-toolkit/v5/logging"
)

func aiTestTarget() *Target {
	return &Target{Key: Key{MatchingKey: "user-123"}}
}

func newAiTestClient(logger logging.LoggerInterface, mockEval *mockEvaluator) (*ConfigsClientImpl, *mockImpressionManager) {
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

type fakeClient struct{}

func (fakeClient) GetConfig(string, *Target, *EvaluationOptions) Config { return nil }
func (fakeClient) Track(string, string, string, *float64, map[string]interface{}) bool {
	return false
}
func (fakeClient) BlockUntilReady() error { return nil }
func (fakeClient) IsReady() bool          { return true }
func (fakeClient) Destroy()               {}

func TestGetAiConfig_ForeignClientImplementation(t *testing.T) {
	got := GetAiConfig[aiconfig.LlmCall](fakeClient{}, "ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)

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
		call           func(*ConfigsClientImpl)
		wantImpression bool
		wantEntityType string
	}{
		{
			name:   "GetAiConfig, non-control",
			result: aiResult("on"),
			call: func(c *ConfigsClientImpl) {
				GetAiConfig[aiconfig.LlmCall](c, "ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)
			},
			wantImpression: true,
			wantEntityType: entityTypeAiConfig,
		},
		{
			name:   "GetAiConfig, control",
			result: aiResult(evaluator.Control),
			call: func(c *ConfigsClientImpl) {
				GetAiConfig[aiconfig.LlmCall](c, "ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)
			},
			wantImpression: true,
			wantEntityType: entityTypeAiConfig,
		},
		{
			name:           "GetConfig on standard config",
			result:         stdResult("on"),
			call:           func(c *ConfigsClientImpl) { c.GetConfig("standard-config", aiTestTarget(), nil) },
			wantImpression: true,
			wantEntityType: entityTypeConfig,
		},
		{
			name:           "GetConfig on standard config, control",
			result:         stdResult(evaluator.Control),
			call:           func(c *ConfigsClientImpl) { c.GetConfig("standard-config", aiTestTarget(), nil) },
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
			call: func(c *ConfigsClientImpl) {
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
			call:           func(c *ConfigsClientImpl) { c.GetConfig("ai-config", aiTestTarget(), nil) },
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

// ── Fallback configs are not applied to AI configs ──────────────────────────

func TestGetAiConfig_FallbackConfigsNotApplied(t *testing.T) {
	logger := logging.NewLogger(nil)
	cfg := &settings.ConfigsClientSettings{
		Advanced: settings.AdvancedConfig{
			FallbackConfigs: &settings.FallbackConfigs{
				ByName: map[string]settings.FallbackConfig{
					"ai-config": {Variant: "fallback_treatment", Value: map[string]interface{}{"fallback": "true"}},
				},
			},
		},
	}
	client := createTestClient(true, cfg, logger, &mockEvaluator{result: nil})
	client.storages = sdkStorages{impressions: &mockImpressionStorage{}}

	got := GetAiConfig[aiconfig.LlmCall](client, "ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)

	assertControl(t, aiconfig.LlmCall{}, got)
}

// ── Compile-level: type inference with no explicit type argument ────────────

func TestGetAiConfig_TypeInferenceCompiles(t *testing.T) {
	logger := logging.NewLogger(nil)
	mockEval := &mockEvaluator{result: &evaluator.Result{Treatment: "on", Label: "l", Type: "ai", Subtype: "llm_call"}}
	client, _ := newAiTestClient(logger, mockEval)

	// No explicit [aiconfig.LlmCall] type argument: T must be inferred from the parser argument.
	got := GetAiConfig(client, "ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)
	if got == nil {
		t.Fatal("expected non-nil wrapper")
	}

	customParser := aiconfig.ParserFunc[AnthropicCall](func(source aiconfig.ParseSource) (*AnthropicCall, error) {
		return &AnthropicCall{}, nil
	})
	got2 := GetAiConfig(client, "ai-config", customParser, aiTestTarget(), nil)
	if got2 == nil {
		t.Fatal("expected non-nil wrapper")
	}
}
