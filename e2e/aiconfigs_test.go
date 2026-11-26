package e2e

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/splitio/go-configs-client/aiconfig"
	"github.com/splitio/go-configs-client/client"
	"github.com/splitio/go-configs-client/settings"
)

const aiConfigsFile = "testdata/ai-configs.configs.json"

// TestAiConfigs serves AI configs from the mock backend and checks, for each one, that the SDK
// receives the variant value unchanged and that the built-in parser turns it into the expected
// LlmCall through both forms of GetAiConfig.
//
// The fixtures cover both wire formats: the AI config schema's nested "prompt" and
// "model_parameters" objects (ai_full, ai_minimal, ai_sparse), the flat fields of configs written
// before those objects existed (ai_legacy), and a config carrying both at once (ai_mixed).
func TestAiConfigs(t *testing.T) {
	server := setupMockServer(t, aiConfigsFile)
	defer server.Close()

	cfg := settings.Default()
	cfg.Advanced.ConfigsURL = server.URL
	cfg.Advanced.AuthServiceURL = server.URL
	cfg.Advanced.EventsURL = server.URL
	cfg.BlockUntilReady = 15
	cfg.LoggerConfig.LogLevel = 2

	cli, err := client.NewClient("test-api-key", cfg)
	if err != nil {
		t.Fatalf("Failed to create client: %v", err)
	}
	defer cli.Destroy()
	if err := cli.BlockUntilReady(); err != nil {
		t.Fatalf("Client failed to become ready: %v", err)
	}

	wireValues := readVariantValues(t, aiConfigsFile)
	target := &client.Target{Key: client.Key{MatchingKey: "user-123"}}

	cases := []struct {
		name    string
		variant string
		want    aiconfig.LlmCall
	}{
		{
			// The schema's own example: every section modeled, and "guardrails" — the one section
			// the payload does not expose — ignored without getting in the way.
			name:    "ai_full",
			variant: "full",
			want: aiconfig.LlmCall{
				Provider: "anthropic",
				Model:    "claude-sonnet-5-5",
				Effort:   "medium",
				Prompt: &aiconfig.Prompt{
					System: "You are a helpful assistant.",
					Messages: []aiconfig.Message{
						{Role: "user", Content: "What is the weather?"},
						{Role: "assistant", Content: "Which city?"},
						{Role: "user", Content: "Buenos Aires"},
					},
				},
				Limits: &aiconfig.Limits{
					MaxRunTokens:     intp(60000),
					MaxSessionTokens: intp(500000),
					MaxSteps:         intp(20),
					FallbackResponse: "I could not finish this within its limits. Try a narrower question.",
					// A budget the schema allows but does not name stays reachable.
					Extra: map[string]any{"max_spend_usd": 0.5},
				},
				// Carried through as served, including the key the SDK does not interpret.
				ModelParameters: map[string]any{
					"max_tokens":     4096,
					"temperature":    0.7,
					"top_p":          0.4,
					"stop_sequences": []any{"END"},
				},
				Tools:            &aiconfig.Tools{Allowed: []string{"get_weather", "search_docs"}},
				CustomProperties: map[string]any{"owner_team": "support-ai"},

				SystemPrompt: "You are a helpful assistant.",
				UserPrompt:   "Buenos Aires", // the latest user message, not the first
				Temperature:  f64(0.7),
				MaxTokens:    intp(4096), // from model_parameters, never from limits
				TopP:         f64(0.4),
			},
		},
		{
			// Only a provider, model and system prompt: every other field is unset, and the prompt
			// carries no conversation.
			name:    "ai_minimal",
			variant: "minimal",
			want: aiconfig.LlmCall{
				Provider:     "openai",
				Model:        "gpt-5",
				Prompt:       &aiconfig.Prompt{System: "Be brief"},
				SystemPrompt: "Be brief",
			},
		},
		{
			// No provider and no prompt at all. Every field of the schema is optional, so this is
			// a valid config that governs only the model and the effort.
			name:    "ai_sparse",
			variant: "sparse",
			want: aiconfig.LlmCall{
				Model:  "gemini-3",
				Effort: "low",
			},
		},
		{
			// The legacy schema, with no subtype on the wire (an AI config defaults to llm_call).
			// Its fields set their current-schema aliases, so a caller reading only Prompt and
			// ModelParameters still sees the whole config.
			name:    "ai_legacy",
			variant: "legacy",
			want: aiconfig.LlmCall{
				Provider: "openai",
				Model:    "gpt-4",
				Prompt: &aiconfig.Prompt{
					System:   "You are a helpful assistant",
					Messages: []aiconfig.Message{{Role: "user", Content: "Summarize this"}},
				},
				ModelParameters: map[string]any{"temperature": 0.2, "max_tokens": 1024, "top_p": 0.9},

				SystemPrompt: "You are a helpful assistant",
				UserPrompt:   "Summarize this",
				Temperature:  f64(0.2),
				MaxTokens:    intp(1024),
				TopP:         f64(0.9),
			},
		},
		{
			// Both schemas at once: each pair of aliases resolves on its own, the current schema
			// winning, so the legacy values fill only what it leaves out.
			name:    "ai_mixed",
			variant: "mixed",
			want: aiconfig.LlmCall{
				Provider: "anthropic",
				Model:    "claude-sonnet-5-5",
				Prompt: &aiconfig.Prompt{
					System:   "legacy system prompt",                                            // prompt has no "system"
					Messages: []aiconfig.Message{{Role: "user", Content: "nested user prompt"}}, // prompt.messages wins
				},
				// model_parameters wins where it sets a value, and is filled in from the legacy
				// fields where it does not, so it always agrees with the aliases below.
				ModelParameters: map[string]any{"temperature": 0.9, "max_tokens": 10, "top_p": 0.2},

				SystemPrompt: "legacy system prompt",
				UserPrompt:   "nested user prompt",
				Temperature:  f64(0.9), // model_parameters wins
				MaxTokens:    intp(10), // model_parameters omits it
				TopP:         f64(0.2), // model_parameters omits it
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := client.GetAiConfig(cli, c.name, aiconfig.LlmCallParserInstance, target, nil)

			if got.Variant() != c.variant {
				t.Fatalf("Variant() = %q, want %q", got.Variant(), c.variant)
			}
			if want := wireValues[c.name][c.variant]; !reflect.DeepEqual(got.Value(), want) {
				t.Errorf("Value() = %v, want the variant value as served: %v", got.Value(), want)
			}

			payload := got.ParsedValue()
			if payload == nil {
				t.Fatal("ParsedValue() is nil, want the parsed payload")
			}
			if !reflect.DeepEqual(*payload, c.want) {
				t.Errorf("ParsedValue() = %s, want %s", showLlmCall(*payload), showLlmCall(c.want))
			}

			untyped := cli.GetAiConfig(c.name, aiconfig.LlmCallParserInstance, target, nil)
			if p, ok := untyped.ParsedValue().(*aiconfig.LlmCall); !ok || !reflect.DeepEqual(p, payload) {
				t.Errorf("untyped ParsedValue() = %+v, want the same payload as the typed form", untyped.ParsedValue())
			}
		})
	}
}

// TestAiConfigsUnmodeledSectionsStayReachable checks that the sections the parser does not model
// are still available to callers, unchanged, through the config's raw value.
func TestAiConfigsUnmodeledSectionsStayReachable(t *testing.T) {
	server := setupMockServer(t, aiConfigsFile)
	defer server.Close()

	cfg := settings.Default()
	cfg.Advanced.ConfigsURL = server.URL
	cfg.Advanced.AuthServiceURL = server.URL
	cfg.Advanced.EventsURL = server.URL
	cfg.BlockUntilReady = 15
	cfg.LoggerConfig.LogLevel = 2

	cli, err := client.NewClient("test-api-key", cfg)
	if err != nil {
		t.Fatalf("Failed to create client: %v", err)
	}
	defer cli.Destroy()
	if err := cli.BlockUntilReady(); err != nil {
		t.Fatalf("Client failed to become ready: %v", err)
	}

	target := &client.Target{Key: client.Key{MatchingKey: "user-123"}}
	value := client.GetAiConfig(cli, "ai_full", aiconfig.LlmCallParserInstance, target, nil).Value()

	guardrails, ok := value["guardrails"].(map[string]any)
	if !ok {
		t.Fatalf("guardrails missing from Value(): %v", value)
	}
	if guardrails["blocked_response"] != "I can't help with that request." {
		t.Errorf("guardrails.blocked_response = %v", guardrails["blocked_response"])
	}
	policies, ok := guardrails["policies"].(map[string]any)
	if !ok || len(policies) != 2 {
		t.Errorf("guardrails.policies = %v, want the two policies as served", guardrails["policies"])
	}

	limits, ok := value["limits"].(map[string]any)
	if !ok {
		t.Fatalf("limits missing from Value(): %v", value)
	}
	if limits["fallback_response"] != "I could not finish this within its limits. Try a narrower question." {
		t.Errorf("limits.fallback_response = %v", limits["fallback_response"])
	}
	if limits["max_run_tokens"] != 60000.0 {
		t.Errorf("limits.max_run_tokens = %v, want 60000", limits["max_run_tokens"])
	}

	tools, ok := value["tools"].(map[string]any)
	if !ok || !reflect.DeepEqual(tools["allowed"], []any{"get_weather", "search_docs"}) {
		t.Errorf("tools = %v", value["tools"])
	}

	if custom, ok := value["custom_properties"].(map[string]any); !ok || custom["owner_team"] != "support-ai" {
		t.Errorf("custom_properties = %v", value["custom_properties"])
	}

	// Keys the parser does read are not consumed: the raw value is served through untouched.
	parameters, ok := value["model_parameters"].(map[string]any)
	if !ok || parameters["stop_sequences"] == nil || parameters["temperature"] != 0.7 {
		t.Errorf("model_parameters = %v, want the object as served", value["model_parameters"])
	}
}

func f64(v float64) *float64 { return &v }
func intp(v int) *int        { return &v }

// showLlmCall renders an LlmCall with its pointer fields dereferenced, so a failure message is
// readable rather than a list of addresses.
func showLlmCall(c aiconfig.LlmCall) string {
	out, err := json.Marshal(c)
	if err != nil {
		return "<unrenderable LlmCall>"
	}
	return string(out)
}

// readVariantValues decodes a configs fixture into config identifier → variant name → value, the
// form the SDK is expected to return from Value().
func readVariantValues(t *testing.T, file string) map[string]map[string]map[string]any {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("Failed to read %s: %v", file, err)
	}
	var fixture struct {
		Configs struct {
			Updated []struct {
				Identifier string                    `json:"identifier"`
				Variants   map[string]map[string]any `json:"variants"`
			} `json:"updated"`
		} `json:"configs"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatalf("Failed to parse %s: %v", file, err)
	}
	out := make(map[string]map[string]map[string]any, len(fixture.Configs.Updated))
	for _, c := range fixture.Configs.Updated {
		out[c.Identifier] = c.Variants
	}
	return out
}
