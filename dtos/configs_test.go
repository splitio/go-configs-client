package dtos

import (
	"encoding/json"
	"testing"
)

func TestConfigDTOEffectiveType(t *testing.T) {
	cases := []struct {
		name string
		in   ConfigType
		want ConfigType
	}{
		{"absent defaults to standard", "", ConfigTypeStandard},
		{"explicit standard", ConfigTypeStandard, ConfigTypeStandard},
		{"explicit ai", ConfigTypeAI, ConfigTypeAI},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			config := ConfigDTO{Type: c.in}
			if got := config.EffectiveType(); got != c.want {
				t.Errorf("expected %q, got %q", c.want, got)
			}
		})
	}
}

func TestConfigDTOEffectiveSubtype(t *testing.T) {
	cases := []struct {
		name    string
		typ     ConfigType
		subtype ConfigSubtype
		want    ConfigSubtype
	}{
		{"ai config, absent subtype defaults to llm_call", ConfigTypeAI, "", ConfigSubtypeLLMCall},
		{"ai config, explicit llm_call", ConfigTypeAI, ConfigSubtypeLLMCall, ConfigSubtypeLLMCall},
		{"standard config, absent subtype stays empty", ConfigTypeStandard, "", ""},
		{"unset type (defaults to standard), absent subtype stays empty", "", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			config := ConfigDTO{Type: c.typ, Subtype: c.subtype}
			if got := config.EffectiveSubtype(); got != c.want {
				t.Errorf("expected %q, got %q", c.want, got)
			}
		})
	}
}

func TestConfigDTOTypeSubtypeUnmarshal(t *testing.T) {
	raw := `{"identifier":"my-ai-config","type":"ai","subtype":"llm_call"}`

	var config ConfigDTO
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if config.EffectiveType() != ConfigTypeAI {
		t.Errorf("expected type 'ai', got '%s'", config.EffectiveType())
	}
	if config.EffectiveSubtype() != ConfigSubtypeLLMCall {
		t.Errorf("expected subtype 'llm_call', got '%s'", config.EffectiveSubtype())
	}
}

func TestConfigDTOTypeSubtypeAbsentFromWireDefaultsToStandard(t *testing.T) {
	raw := `{"identifier":"my-standard-config"}`

	var config ConfigDTO
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if config.EffectiveType() != ConfigTypeStandard {
		t.Errorf("expected type 'standard', got '%s'", config.EffectiveType())
	}
	if config.EffectiveSubtype() != "" {
		t.Errorf("expected subtype '' for a standard config, got '%s'", config.EffectiveSubtype())
	}
}
