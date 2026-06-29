package client

import (
	"testing"
)

func TestNewConfig(t *testing.T) {
	t.Run("creates config with variant and data", func(t *testing.T) {
		data := map[string]interface{}{
			"key1": "value1",
			"key2": 42,
		}
		config := newConfig("on", data)

		if config.Variant() != "on" {
			t.Errorf("expected variant 'on', got '%s'", config.Variant())
		}

		value := config.Value()
		if len(value) != 2 {
			t.Errorf("expected 2 values, got %d", len(value))
		}
	})

	t.Run("handles nil data", func(t *testing.T) {
		config := newConfig("control", nil)

		if config.Variant() != "control" {
			t.Errorf("expected variant 'control', got '%s'", config.Variant())
		}

		value := config.Value()
		if value == nil {
			t.Error("expected empty map, got nil")
		}
		if len(value) != 0 {
			t.Errorf("expected empty map, got %d elements", len(value))
		}
	})
}

func TestConfigValueVariant(t *testing.T) {
	t.Run("returns correct variant", func(t *testing.T) {
		config := newConfig("treatment_a", nil)
		if config.Variant() != "treatment_a" {
			t.Errorf("expected 'treatment_a', got '%s'", config.Variant())
		}
	})

	t.Run("returns control for nil config", func(t *testing.T) {
		var config *configImpl
		if config.Variant() != "control" {
			t.Errorf("expected 'control', got '%s'", config.Variant())
		}
	})
}

func TestConfigValueValue(t *testing.T) {
	t.Run("returns full config data", func(t *testing.T) {
		data := map[string]interface{}{
			"color":   "blue",
			"size":    "large",
			"enabled": true,
		}
		config := newConfig("on", data)

		value := config.Value()
		if len(value) != 3 {
			t.Errorf("expected 3 elements, got %d", len(value))
		}
		if value["color"] != "blue" {
			t.Errorf("expected color 'blue', got '%v'", value["color"])
		}
	})

	t.Run("returns empty map for nil data", func(t *testing.T) {
		config := newConfig("control", nil)
		value := config.Value()
		if value == nil {
			t.Error("expected empty map, got nil")
		}
		if len(value) != 0 {
			t.Errorf("expected empty map, got %d elements", len(value))
		}
	})

	t.Run("returns empty map for nil config", func(t *testing.T) {
		var config *configImpl
		value := config.Value()
		if value == nil {
			t.Error("expected empty map, got nil")
		}
		if len(value) != 0 {
			t.Errorf("expected empty map, got %d elements", len(value))
		}
	})
}

