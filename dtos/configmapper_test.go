package dtos

import (
	"testing"
)

func TestConvertConfigToDefinitionBasic(t *testing.T) {
	t.Run("converts simple config with no targeting", func(t *testing.T) {
		config := ConfigDTO{
			Identifier:   "test-config",
			ChangeNumber: 1234567890,
			Default:      "off",
			Variants: map[string]interface{}{
				"on":  map[string]interface{}{"color": "blue"},
				"off": map[string]interface{}{"color": "red"},
			},
		}

		definition, err := ConvertConfigToDefinition(config)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if definition.Name != "test-config" {
			t.Errorf("expected name 'test-config', got '%s'", definition.Name)
		}

		if definition.DefaultTreatment != "off" {
			t.Errorf("expected default treatment 'off', got '%s'", definition.DefaultTreatment)
		}

		if definition.Algo != 2 {
			t.Errorf("expected algo 2 (Murmur3), got %d", definition.Algo)
		}

		if definition.Status != "ACTIVE" {
			t.Errorf("expected status 'ACTIVE', got '%s'", definition.Status)
		}

		if definition.TrafficTypeName != "user" {
			t.Errorf("expected traffic type 'user', got '%s'", definition.TrafficTypeName)
		}

		// Should have one ALL_KEYS condition
		if len(definition.Conditions) != 1 {
			t.Fatalf("expected 1 condition, got %d", len(definition.Conditions))
		}

		if definition.Conditions[0].MatcherGroup.Matchers[0].MatcherType != "ALL_KEYS" {
			t.Errorf("expected ALL_KEYS matcher, got '%s'", definition.Conditions[0].MatcherGroup.Matchers[0].MatcherType)
		}

		// Check configurations
		if len(definition.Configurations) != 2 {
			t.Fatalf("expected 2 configurations, got %d", len(definition.Configurations))
		}

		if definition.Configurations["on"] != `{"color":"blue"}` {
			t.Errorf("unexpected 'on' configuration: %s", definition.Configurations["on"])
		}

		if definition.Configurations["off"] != `{"color":"red"}` {
			t.Errorf("unexpected 'off' configuration: %s", definition.Configurations["off"])
		}
	})
}

func TestConvertConfigToDefinitionWithTargeting(t *testing.T) {
	t.Run("converts config with targeting rules", func(t *testing.T) {
		attr := "plan"
		config := ConfigDTO{
			Identifier:   "feature-config",
			ChangeNumber: 9876543210,
			Default:      "control",
			Variants: map[string]interface{}{
				"premium": map[string]interface{}{"features": []string{"a", "b", "c"}},
				"control": map[string]interface{}{"features": []string{}},
			},
			Targeting: &TargetingDTO{
				Default:               "control",
				Seed:                  9876543210,
				TrafficAllocation:     100,
				TrafficAllocationSeed: 9876543210,
				Conditions: []ConfigConditionDTO{
					{
						Type:     "WHITELIST",
						Combiner: "AND",
						Matchers: []ConfigMatcherDTO{
							{
								Type:      "EQUAL_TO",
								Attribute: &attr,
								Data:      map[string]interface{}{"value": "premium"},
							},
						},
						Partitions: []PartitionDTO{
							{
								Variant: "premium",
								Size:    100,
							},
						},
					},
				},
			},
		}

		definition, err := ConvertConfigToDefinition(config)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// Should have one condition from targeting
		if len(definition.Conditions) != 1 {
			t.Fatalf("expected 1 condition, got %d", len(definition.Conditions))
		}

		condition := definition.Conditions[0]
		if len(condition.MatcherGroup.Matchers) != 1 {
			t.Fatalf("expected 1 matcher, got %d", len(condition.MatcherGroup.Matchers))
		}

		matcher := condition.MatcherGroup.Matchers[0]
		if matcher.MatcherType != "EQUAL_TO" {
			t.Errorf("expected EQUAL_TO matcher, got '%s'", matcher.MatcherType)
		}

		if matcher.KeySelector == nil || matcher.KeySelector.Attribute == nil {
			t.Fatal("expected attribute to be set")
		}

		if *matcher.KeySelector.Attribute != "plan" {
			t.Errorf("expected attribute 'plan', got '%s'", *matcher.KeySelector.Attribute)
		}

		// Check partition
		if len(condition.Partitions) != 1 {
			t.Fatalf("expected 1 partition, got %d", len(condition.Partitions))
		}

		if condition.Partitions[0].Treatment != "premium" {
			t.Errorf("expected treatment 'premium', got '%s'", condition.Partitions[0].Treatment)
		}

		if condition.Partitions[0].Size != 100 {
			t.Errorf("expected size 100, got %d", condition.Partitions[0].Size)
		}
	})
}

func TestConvertConfigToDefinitionWithBuckets(t *testing.T) {
	t.Run("converts config with traffic allocation buckets", func(t *testing.T) {
		config := ConfigDTO{
			Identifier:   "rollout-config",
			ChangeNumber: 1111111111,
			Default:      "off",
			Variants: map[string]interface{}{
				"on":  map[string]interface{}{"enabled": true},
				"off": map[string]interface{}{"enabled": false},
			},
			Targeting: &TargetingDTO{
				Default:               "off",
				Seed:                  1111111111,
				TrafficAllocation:     100,
				TrafficAllocationSeed: 1111111111,
				Conditions: []ConfigConditionDTO{
					{
						Type:     "ROLLOUT",
						Combiner: "AND",
						Matchers: []ConfigMatcherDTO{
							{
								Type: "ALL_KEYS",
								Data: map[string]interface{}{},
							},
						},
						Partitions: []PartitionDTO{
							{Variant: "on", Size: 25},
							{Variant: "off", Size: 75},
						},
					},
				},
			},
		}

		definition, err := ConvertConfigToDefinition(config)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if len(definition.Conditions) != 1 {
			t.Fatalf("expected 1 condition, got %d", len(definition.Conditions))
		}

		partitions := definition.Conditions[0].Partitions
		if len(partitions) != 2 {
			t.Fatalf("expected 2 partitions, got %d", len(partitions))
		}

		if partitions[0].Treatment != "on" || partitions[0].Size != 25 {
			t.Errorf("unexpected first partition: %+v", partitions[0])
		}

		if partitions[1].Treatment != "off" || partitions[1].Size != 75 {
			t.Errorf("unexpected second partition: %+v", partitions[1])
		}
	})
}

func TestConvertConfigToDefinitionWithSets(t *testing.T) {
	t.Run("converts config with flag sets", func(t *testing.T) {
		config := ConfigDTO{
			Identifier:   "config-with-sets",
			ChangeNumber: 2222222222,
			Default:      "off",
			Sets:         []string{"backend", "frontend"},
			Variants: map[string]interface{}{
				"on":  map[string]interface{}{},
				"off": map[string]interface{}{},
			},
		}

		definition, err := ConvertConfigToDefinition(config)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if len(definition.Sets) != 2 {
			t.Fatalf("expected 2 sets, got %d", len(definition.Sets))
		}

		if definition.Sets[0] != "backend" || definition.Sets[1] != "frontend" {
			t.Errorf("unexpected sets: %v", definition.Sets)
		}
	})
}

func TestConvertConfigToDefinitionErrors(t *testing.T) {
	t.Run("returns error for empty config name", func(t *testing.T) {
		config := ConfigDTO{
			Identifier: "",
			Default:    "off",
			Variants:   map[string]interface{}{"off": map[string]interface{}{}},
		}

		_, err := ConvertConfigToDefinition(config)
		if err == nil {
			t.Error("expected error for empty config name")
		}
	})

	t.Run("handles configs with no variants (flag-style)", func(t *testing.T) {
		config := ConfigDTO{
			Identifier: "test",
			Default:    "off",
			Variants:   map[string]interface{}{},
			Targeting: &TargetingDTO{
				Default: "off",
				Seed:    123456,
				Conditions: []ConfigConditionDTO{
					{
						Partitions: []PartitionDTO{
							{Variant: "on", Size: 100},
						},
						Matchers: []ConfigMatcherDTO{
							{Type: "ALL_KEYS"},
						},
					},
				},
			},
		}

		definition, err := ConvertConfigToDefinition(config)
		if err != nil {
			t.Fatalf("unexpected error for config with no variants: %v", err)
		}

		// Should auto-generate empty configurations for treatments found in targeting
		if definition.Configurations["on"] != "{}" {
			t.Errorf("expected empty configuration for 'on', got: %s", definition.Configurations["on"])
		}
		if definition.Configurations["off"] != "{}" {
			t.Errorf("expected empty configuration for 'off', got: %s", definition.Configurations["off"])
		}

		if definition.DefaultTreatment != "off" {
			t.Errorf("expected default treatment 'off', got: %s", definition.DefaultTreatment)
		}
	})

	t.Run("returns error for empty variant name", func(t *testing.T) {
		config := ConfigDTO{
			Identifier: "test",
			Default:    "off",
			Variants: map[string]interface{}{
				"": map[string]interface{}{},
			},
		}

		_, err := ConvertConfigToDefinition(config)
		if err == nil {
			t.Error("expected error for empty variant name")
		}
	})

	t.Run("returns error for bucket sizes exceeding 100%", func(t *testing.T) {
		config := ConfigDTO{
			Identifier: "test",
			Default:    "off",
			Variants: map[string]interface{}{
				"on":  map[string]interface{}{},
				"off": map[string]interface{}{},
			},
			Targeting: &TargetingDTO{
				Default:               "off",
				Seed:                  1234567890,
				TrafficAllocation:     100,
				TrafficAllocationSeed: 1234567890,
				Conditions: []ConfigConditionDTO{
					{
						Type:     "ROLLOUT",
						Combiner: "AND",
						Matchers: []ConfigMatcherDTO{
							{Type: "ALL_KEYS", Data: map[string]interface{}{}},
						},
						Partitions: []PartitionDTO{
							{Variant: "on", Size: 60},
							{Variant: "off", Size: 50}, // Total: 110%
						},
					},
				},
			},
		}

		_, err := ConvertConfigToDefinition(config)
		if err == nil {
			t.Error("expected error for bucket sizes exceeding 100%")
		}
	})
}

func TestStringifyDefinition(t *testing.T) {
	t.Run("stringifies object definition", func(t *testing.T) {
		def := map[string]interface{}{
			"key": "value",
			"num": 42,
		}

		result, err := stringifyDefinition(def)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if result != `{"key":"value","num":42}` {
			t.Errorf("unexpected result: %s", result)
		}
	})

	t.Run("returns empty object for nil definition", func(t *testing.T) {
		result, err := stringifyDefinition(nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if result != "{}" {
			t.Errorf("expected '{}', got '%s'", result)
		}
	})

	t.Run("handles array definition", func(t *testing.T) {
		def := []interface{}{"a", "b", "c"}

		result, err := stringifyDefinition(def)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if result != `["a","b","c"]` {
			t.Errorf("unexpected result: %s", result)
		}
	})

	t.Run("handles string definition", func(t *testing.T) {
		def := "simple-string"

		result, err := stringifyDefinition(def)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if result != `"simple-string"` {
			t.Errorf("unexpected result: %s", result)
		}
	})
}

func TestCreateAllKeysCondition(t *testing.T) {
	t.Run("creates correct ALL_KEYS condition", func(t *testing.T) {
		condition := createAllKeysCondition("default_variant")

		if condition.ConditionType != "ROLLOUT" {
			t.Errorf("unexpected condition type: %s", condition.ConditionType)
		}

		if len(condition.MatcherGroup.Matchers) != 1 {
			t.Fatalf("expected 1 matcher, got %d", len(condition.MatcherGroup.Matchers))
		}

		matcher := condition.MatcherGroup.Matchers[0]
		if matcher.MatcherType != "ALL_KEYS" {
			t.Errorf("expected ALL_KEYS matcher, got '%s'", matcher.MatcherType)
		}

		if matcher.Negate {
			t.Error("expected Negate to be false")
		}

		if matcher.KeySelector != nil {
			t.Error("expected nil KeySelector for ALL_KEYS")
		}

		if len(condition.Partitions) != 1 {
			t.Fatalf("expected 1 partition, got %d", len(condition.Partitions))
		}

		if condition.Partitions[0].Treatment != "default_variant" {
			t.Errorf("expected treatment 'default_variant', got '%s'", condition.Partitions[0].Treatment)
		}

		if condition.Partitions[0].Size != 100 {
			t.Errorf("expected size 100, got %d", condition.Partitions[0].Size)
		}
	})
}

func TestConvertConfigWithPrerequisites(t *testing.T) {
	t.Run("converts config with prerequisites", func(t *testing.T) {
		config := ConfigDTO{
			Identifier:   "feature-with-prereqs",
			ChangeNumber: 1234567890,
			Default:      "off",
			Variants: map[string]interface{}{
				"on":  map[string]interface{}{"enabled": true},
				"off": map[string]interface{}{"enabled": false},
			},
			Targeting: &TargetingDTO{
				Default:               "on",
				Seed:                  12345,
				TrafficAllocation:     100,
				TrafficAllocationSeed: 67890,
				Conditions: []ConfigConditionDTO{
					{
						Type:     "ROLLOUT",
						Combiner: "AND",
						Matchers: []ConfigMatcherDTO{
							{
								Type:    "ALL_KEYS",
								Negate:  false,
								Data:    map[string]interface{}{},
							},
						},
						Partitions: []PartitionDTO{
							{
								Variant: "on",
								Size:    100,
							},
						},
					},
				},
				Prerequisites: []PrerequisiteDTO{
					{
						ConfigIdentifier: "parent-config",
						Variants:         []string{"enabled", "active"},
					},
					{
						ConfigIdentifier: "another-prereq",
						Variants:         []string{"on"},
					},
				},
			},
		}

		definition, err := ConvertConfigToDefinition(config)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// Check prerequisites were converted
		if len(definition.Prerequisites) != 2 {
			t.Fatalf("expected 2 prerequisites, got %d", len(definition.Prerequisites))
		}

		// Check first prerequisite
		if definition.Prerequisites[0].FeatureFlagName != "parent-config" {
			t.Errorf("expected prerequisite name 'parent-config', got '%s'", definition.Prerequisites[0].FeatureFlagName)
		}
		if len(definition.Prerequisites[0].Treatments) != 2 {
			t.Errorf("expected 2 treatments, got %d", len(definition.Prerequisites[0].Treatments))
		}
		if definition.Prerequisites[0].Treatments[0] != "enabled" {
			t.Errorf("expected treatment 'enabled', got '%s'", definition.Prerequisites[0].Treatments[0])
		}
		if definition.Prerequisites[0].Treatments[1] != "active" {
			t.Errorf("expected treatment 'active', got '%s'", definition.Prerequisites[0].Treatments[1])
		}

		// Check second prerequisite
		if definition.Prerequisites[1].FeatureFlagName != "another-prereq" {
			t.Errorf("expected prerequisite name 'another-prereq', got '%s'", definition.Prerequisites[1].FeatureFlagName)
		}
		if len(definition.Prerequisites[1].Treatments) != 1 {
			t.Errorf("expected 1 treatment, got %d", len(definition.Prerequisites[1].Treatments))
		}
		if definition.Prerequisites[1].Treatments[0] != "on" {
			t.Errorf("expected treatment 'on', got '%s'", definition.Prerequisites[1].Treatments[0])
		}
	})

	t.Run("converts config without prerequisites", func(t *testing.T) {
		config := ConfigDTO{
			Identifier:   "feature-no-prereqs",
			ChangeNumber: 1234567890,
			Default:      "off",
			Variants: map[string]interface{}{
				"on":  map[string]interface{}{"enabled": true},
				"off": map[string]interface{}{"enabled": false},
			},
			Targeting: &TargetingDTO{
				Default:               "on",
				Seed:                  12345,
				TrafficAllocation:     100,
				TrafficAllocationSeed: 67890,
				Conditions: []ConfigConditionDTO{
					{
						Type:     "ROLLOUT",
						Combiner: "AND",
						Matchers: []ConfigMatcherDTO{
							{
								Type:   "ALL_KEYS",
								Negate: false,
								Data:   map[string]interface{}{},
							},
						},
						Partitions: []PartitionDTO{
							{
								Variant: "on",
								Size:    100,
							},
						},
					},
				},
				// No prerequisites specified
			},
		}

		definition, err := ConvertConfigToDefinition(config)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// Check prerequisites is nil or empty
		if definition.Prerequisites != nil && len(definition.Prerequisites) > 0 {
			t.Errorf("expected no prerequisites, got %d", len(definition.Prerequisites))
		}
	})
}
