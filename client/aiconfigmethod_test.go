package client

import (
	"errors"
	"testing"

	"github.com/splitio/go-configs-client/aiconfig"
	"github.com/splitio/go-configs-client/settings"
	"github.com/splitio/go-split-commons/v10/engine/evaluator"
	"github.com/splitio/go-toolkit/v5/logging"
)

func assertUntypedControl(t *testing.T, got UntypedAiConfig) {
	t.Helper()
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

func llmCallEvaluator() *mockEvaluator {
	configStr := `{"provider":"some-provider","model":"m","system_prompt":"You are a helpful assistant","user_prompt":"hi"}`
	return &mockEvaluator{result: &evaluator.Result{
		Treatment: "on", Label: "default rule", Config: &configStr, Type: "ai", Subtype: "llm_call",
	}}
}

func TestGetAiConfigMethod_ResolvesLlmCall(t *testing.T) {
	client, mockImpManager := newAiTestClient(logging.NewLogger(nil), llmCallEvaluator())

	got := client.GetAiConfig("ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)

	if got.Variant() != "on" {
		t.Errorf("Variant() = %q, want on", got.Variant())
	}
	if got.Value()["model"] != "m" {
		t.Errorf("Value() = %v, want model m", got.Value())
	}
	llmCall, ok := got.ParsedValue().(*aiconfig.LlmCall)
	if !ok || llmCall == nil {
		t.Fatalf("ParsedValue() = %T, want non-nil *aiconfig.LlmCall", got.ParsedValue())
	}
	if llmCall.Model != "m" || llmCall.SystemPrompt != "You are a helpful assistant" || llmCall.UserPrompt != "hi" {
		t.Errorf("unexpected fields: %+v", llmCall)
	}
	assertOneImpression(t, mockImpManager, "default rule")
}

// TestGetAiConfigMethod_MatchesPackageFunction pins that the method form delegates to the generic
// function: same variant, value, payload, and impression for the same input.
func TestGetAiConfigMethod_MatchesPackageFunction(t *testing.T) {
	methodClient, methodImpManager := newAiTestClient(logging.NewLogger(nil), llmCallEvaluator())
	funcClient, funcImpManager := newAiTestClient(logging.NewLogger(nil), llmCallEvaluator())
	props := &EvaluationOptions{Properties: map[string]interface{}{"k": "v"}}

	viaMethod := methodClient.GetAiConfig("ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), props)
	viaFunc := GetAiConfig(funcClient, "ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), props)

	if viaMethod.Variant() != viaFunc.Variant() {
		t.Errorf("Variant() = %q, want %q", viaMethod.Variant(), viaFunc.Variant())
	}
	if viaMethod.ParsedValue().(*aiconfig.LlmCall).Model != viaFunc.ParsedValue().Model {
		t.Errorf("ParsedValue() = %+v, want %+v", viaMethod.ParsedValue(), viaFunc.ParsedValue())
	}
	methodImp := assertOneImpression(t, methodImpManager, "default rule")
	funcImp := assertOneImpression(t, funcImpManager, "default rule")
	if methodImp.Properties != funcImp.Properties || methodImp.DefinitionName != funcImp.DefinitionName || methodImp.EntityType != funcImp.EntityType {
		t.Errorf("impression = %+v, want %+v", methodImp, funcImp)
	}
}

func TestGetAiConfigMethod_NilParser(t *testing.T) {
	client, mockImpManager := newAiTestClient(logging.NewLogger(nil), llmCallEvaluator())

	assertUntypedControl(t, client.GetAiConfig("ai-config", nil, aiTestTarget(), nil))
	assertNoImpressions(t, mockImpManager)
}

func TestGetAiConfigMethod_NilClient(t *testing.T) {
	var client *ConfigsClient

	assertUntypedControl(t, client.GetAiConfig("ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil))
}

func TestGetAiConfigMethod_StandardConfigTypeGate(t *testing.T) {
	configStr := `{"model":"m"}`
	mockEval := &mockEvaluator{result: &evaluator.Result{Treatment: "on", Label: "l", Config: &configStr}}
	client, mockImpManager := newAiTestClient(logging.NewLogger(nil), mockEval)

	assertUntypedControl(t, client.GetAiConfig("ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil))
	assertOneImpression(t, mockImpManager, "exception")
}

func TestGetAiConfigMethod_Fallback(t *testing.T) {
	client, _ := newAiFallbackTestClient(true, aiFallbackSettings(map[string]settings.FallbackConfig{"ai-config": llmCallFallback()}, nil), &mockEvaluator{result: nil})

	got := client.GetAiConfig("ai-config", aiconfig.LlmCallParserInstance, aiTestTarget(), nil)

	if got.Variant() != "fallback_variant" {
		t.Errorf("Variant() = %q, want fallback_variant", got.Variant())
	}
	if llmCall, ok := got.ParsedValue().(*aiconfig.LlmCall); !ok || llmCall.Model != "fallback-model" {
		t.Errorf("ParsedValue() = %+v, want the parsed fallback value", got.ParsedValue())
	}
}

func TestGetAiConfigMethod_CustomParsers(t *testing.T) {
	client, _ := newAiTestClient(logging.NewLogger(nil), llmCallEvaluator())

	viaFunc := aiconfig.ParserFunc[AnthropicCall](func(aiconfig.ParseSource) (*AnthropicCall, error) {
		return &AnthropicCall{}, nil
	})
	if _, ok := client.GetAiConfig("ai-config", viaFunc, aiTestTarget(), nil).ParsedValue().(*AnthropicCall); !ok {
		t.Error("ParserFunc: ParsedValue() is not a *AnthropicCall")
	}

	var structParser aiconfig.Parser[AnthropicCall] = viaFunc
	if _, ok := client.GetAiConfig("ai-config", aiconfig.Untyped(structParser), aiTestTarget(), nil).ParsedValue().(*AnthropicCall); !ok {
		t.Error("Untyped: ParsedValue() is not a *AnthropicCall")
	}
}

func TestGetAiConfigMethod_ParserWithoutPayloadKeepsTreatment(t *testing.T) {
	parsers := map[string]aiconfig.UntypedParser{
		"nil":       aiconfig.ParserFunc[aiconfig.LlmCall](func(aiconfig.ParseSource) (*aiconfig.LlmCall, error) { return nil, nil }),
		"error":     aiconfig.ParserFunc[aiconfig.LlmCall](func(aiconfig.ParseSource) (*aiconfig.LlmCall, error) { return nil, errors.New("boom") }),
		"panic":     aiconfig.ParserFunc[aiconfig.LlmCall](func(aiconfig.ParseSource) (*aiconfig.LlmCall, error) { panic("boom") }),
		"untyped":   untypedParserFunc(func(aiconfig.ParseSource) (any, error) { return nil, nil }),
		"untypedEr": untypedParserFunc(func(aiconfig.ParseSource) (any, error) { return nil, errors.New("boom") }),
	}
	for name, parser := range parsers {
		t.Run(name, func(t *testing.T) {
			client, mockImpManager := newAiTestClient(logging.NewLogger(nil), llmCallEvaluator())

			got := client.GetAiConfig("ai-config", parser, aiTestTarget(), nil)

			if got.Variant() != "on" {
				t.Errorf("Variant() = %q, want on", got.Variant())
			}
			if got.ParsedValue() != nil {
				t.Errorf("ParsedValue() = %#v, want untyped nil", got.ParsedValue())
			}
			assertOneImpression(t, mockImpManager, "default rule")
		})
	}
}

// untypedParserFunc is a caller-written UntypedParser that doesn't go through aiconfig's adapters.
type untypedParserFunc func(aiconfig.ParseSource) (any, error)

func (f untypedParserFunc) ParseUntyped(source aiconfig.ParseSource) (any, error) {
	return f(source)
}
