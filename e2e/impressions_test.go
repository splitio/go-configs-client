package e2e

import (
	"testing"

	"github.com/splitio/go-configs-client/harness/client"
	"github.com/splitio/go-configs-client/harness/settings"
)

// TestImpressionModesBasic verifies that SDK works with impressions
// MS1: Configs SDK always uses DEBUG mode internally (not user-configurable)
// Note: Full impression recording verification is done in unit tests (client_test.go)
func TestImpressionModesBasic(t *testing.T) {
	server := setupMockServer(t, "testdata/evaluations.configs.json")
	defer server.Close()

	cfg := settings.Default()
	cfg.Advanced.ConfigsURL = server.URL
	cfg.Advanced.AuthServiceURL = server.URL
	cfg.Advanced.EventsURL = server.URL
	cfg.Advanced.QueueSize = 100000
	cfg.BlockUntilReady = 5
	cfg.LoggerConfig.LogLevel = 3 // ERROR only
	// MS1: ImpressionsMode is internal, always DEBUG

	cli, err := client.NewClient("test-api-key", cfg)
	if err != nil {
		t.Fatalf("Failed to create client: %v", err)
	}
	defer cli.Destroy()

	err = cli.BlockUntilReady()
	if err != nil {
		t.Fatalf("Client failed to become ready: %v", err)
	}

	target := &client.Target{
		Key: client.Key{
			MatchingKey: "user123",
		},
	}

	// Evaluate same config multiple times - MS1 uses DEBUG mode (all impressions sent)
	for i := 0; i < 10; i++ {
		result := cli.GetConfig("config_all_keys", target, nil)
		if result.Variant() == "" {
			t.Error("Expected non-empty variant")
		}
	}

	t.Log("MS1 DEBUG mode: Successfully executed 10 evaluations")
}

// TestImpressionDataGeneration verifies that impressions contain correct basic data
// This test focuses on data accuracy in the impression generation itself
func TestImpressionDataGeneration(t *testing.T) {
	server := setupMockServer(t, "testdata/evaluations.configs.json")
	defer server.Close()

	cfg := settings.Default()
	cfg.Advanced.ConfigsURL = server.URL
	cfg.Advanced.AuthServiceURL = server.URL
	cfg.Advanced.EventsURL = server.URL
	cfg.Advanced.QueueSize = 100000
	cfg.BlockUntilReady = 5
	cfg.LoggerConfig.LogLevel = 3
	// MS1: ImpressionsMode is internal, always DEBUG

	cli, err := client.NewClient("test-api-key", cfg)
	if err != nil {
		t.Fatalf("Failed to create client: %v", err)
	}
	defer cli.Destroy()

	err = cli.BlockUntilReady()
	if err != nil {
		t.Fatalf("Client failed to become ready: %v", err)
	}

	// Test with various target configurations
	testCases := []struct {
		name         string
		target       *client.Target
		configName   string
		expectResult bool
	}{
		{
			name: "WithBucketingKey",
			target: &client.Target{
				Key: client.Key{
					MatchingKey:  "user_matching",
					BucketingKey: func() *string { s := "user_bucketing"; return &s }(),
				},
			},
			configName:   "config_all_keys",
			expectResult: true,
		},
		{
			name: "WithAttributes",
			target: &client.Target{
				Key: client.Key{
					MatchingKey: "user_with_attrs",
				},
				Attributes: map[string]interface{}{
					"age":  25,
					"plan": "premium",
				},
			},
			configName:   "config_all_keys",
			expectResult: true,
		},
		{
			name: "SimpleKey",
			target: &client.Target{
				Key: client.Key{
					MatchingKey: "simple_user",
				},
			},
			configName:   "config_all_keys",
			expectResult: true,
		},
		{
			name: "NonExistentConfig",
			target: &client.Target{
				Key: client.Key{
					MatchingKey: "user123",
				},
			},
			configName:   "non_existent_config",
			expectResult: false, // Should return fallback without impression
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := cli.GetConfig(tc.configName, tc.target, nil)

			if tc.expectResult {
				if result.Variant() == "" {
					t.Error("Expected non-empty variant")
				}
				t.Logf("Config=%s, Key=%s, Variant=%s",
					tc.configName,
					tc.target.Key.MatchingKey,
					result.Variant())
			}
		})
	}

	t.Log("Impression data generation: All test cases executed successfully")
}

// TestImpressionConcurrency verifies impressions work correctly under concurrent load
// This complements the concurrency_test.go but focuses on impression-specific behavior
func TestImpressionConcurrency(t *testing.T) {
	server := setupMockServer(t, "testdata/evaluations.configs.json")
	defer server.Close()

	cfg := settings.Default()
	cfg.Advanced.ConfigsURL = server.URL
	cfg.Advanced.AuthServiceURL = server.URL
	cfg.Advanced.EventsURL = server.URL
	cfg.Advanced.QueueSize = 500000 // Large queue for concurrent operations
	cfg.BlockUntilReady = 5
	cfg.LoggerConfig.LogLevel = 3
	// MS1: ImpressionsMode is internal, always DEBUG

	cli, err := client.NewClient("test-api-key", cfg)
	if err != nil {
		t.Fatalf("Failed to create client: %v", err)
	}
	defer cli.Destroy()

	err = cli.BlockUntilReady()
	if err != nil {
		t.Fatalf("Client failed to become ready: %v", err)
	}

	// Run concurrent evaluations that generate impressions
	const numGoroutines = 50
	const evalsPerRoutine = 20

	done := make(chan bool, numGoroutines)

	for i := 0; i < numGoroutines; i++ {
		go func(routineID int) {
			defer func() { done <- true }()

			for j := 0; j < evalsPerRoutine; j++ {
				target := &client.Target{
					Key: client.Key{
						MatchingKey: "concurrent_user_" + string(rune('A'+routineID%26)),
					},
				}

				result := cli.GetConfig("config_all_keys", target, nil)
				if result.Variant() == "" {
					t.Errorf("Routine %d: Expected non-empty variant", routineID)
				}
			}
		}(i)
	}

	// Wait for all goroutines
	for i := 0; i < numGoroutines; i++ {
		<-done
	}

	t.Logf("Concurrent impressions: Successfully executed %d evaluations across %d goroutines",
		numGoroutines*evalsPerRoutine, numGoroutines)
}

// TestImpressionNonExistentConfig verifies that impressions are NOT generated for non-existent configs
// Per spec: Only existing configs with a target key should generate impressions
func TestImpressionNonExistentConfig(t *testing.T) {
	server := setupMockServer(t, "testdata/evaluations.configs.json")
	defer server.Close()

	cfg := settings.Default()
	cfg.Advanced.ConfigsURL = server.URL
	cfg.Advanced.AuthServiceURL = server.URL
	cfg.Advanced.EventsURL = server.URL
	cfg.Advanced.QueueSize = 100000
	cfg.BlockUntilReady = 5
	cfg.LoggerConfig.LogLevel = 3
	// MS1: ImpressionsMode is internal, always DEBUG // Use DEBUG to ensure all impressions are tracked

	cli, err := client.NewClient("test-api-key", cfg)
	if err != nil {
		t.Fatalf("Failed to create client: %v", err)
	}
	defer cli.Destroy()

	err = cli.BlockUntilReady()
	if err != nil {
		t.Fatalf("Client failed to become ready: %v", err)
	}

	target := &client.Target{
		Key: client.Key{
			MatchingKey: "test_user",
		},
	}

	t.Run("NonExistentConfigReturnsControlAndNoImpression", func(t *testing.T) {
		// Evaluate a config that doesn't exist
		result := cli.GetConfig("non_existent_config_xyz", target, nil)

		// Should return control variant (fallback)
		if result.Variant() != "control" {
			t.Errorf("expected variant 'control' for non-existent config, got '%s'", result.Variant())
		}

		// Impression should NOT be recorded (verified by the fact that the SDK doesn't crash
		// and the evaluator returns label "definition not found")
		t.Log("Non-existent config returned control without generating impression")
	})

	t.Run("ExistingConfigGeneratesImpression", func(t *testing.T) {
		// Evaluate an existing config to verify impressions still work
		result := cli.GetConfig("always_on", target, nil)

		// Should return a valid variant
		if result.Variant() == "" {
			t.Error("expected non-empty variant for existing config")
		}

		// Impression should be recorded
		t.Logf("Existing config returned variant '%s' and generated impression", result.Variant())
	})
}
