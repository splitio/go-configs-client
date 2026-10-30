package client

import (
	"testing"
	"time"

	localDtos "github.com/splitio/go-configs-client/dtos"
	"github.com/splitio/go-configs-client/settings"
	"github.com/splitio/go-split-commons/v10/dtos"
	"github.com/splitio/go-split-commons/v10/engine/evaluator"
	"github.com/splitio/go-split-commons/v10/flagsets"
	"github.com/splitio/go-split-commons/v10/storage/inmemory/mutexmap"
	"github.com/splitio/go-toolkit/v5/logging"
)

// Mock evaluator for testing
type mockEvaluator struct {
	result *evaluator.Result
}

func (m *mockEvaluator) EvaluateFeature(matchingKey string, bucketingKey *string, feature string, attributes map[string]interface{}) *evaluator.Result {
	return m.result
}

func (m *mockEvaluator) EvaluateFeatures(matchingKey string, bucketingKey *string, features []string, attributes map[string]interface{}) evaluator.Results {
	return evaluator.Results{}
}

func (m *mockEvaluator) EvaluateFeatureByFlagSets(matchingKey string, bucketingKey *string, flagSets []string, attributes map[string]interface{}) evaluator.Results {
	return evaluator.Results{}
}

// Helper to create a test client with the given status
func createTestClient(ready bool, cfg *settings.ConfigsClientSettings, logger logging.LoggerInterface, eval evaluator.Interface) *ConfigsClient {
	if cfg == nil {
		cfg = &settings.ConfigsClientSettings{
			Advanced: settings.AdvancedConfig{},
		}
	}

	// Create fallback calculator from config
	fallbackCalculator := createFallbackTreatmentCalculator(&cfg.Advanced, logger)

	client := &ConfigsClient{
		cfg:                cfg,
		logger:             logger,
		evaluator:          eval,
		fallbackCalculator: fallbackCalculator,
	}
	if ready {
		client.status.Store(sdkStatusReady)
	} else {
		client.status.Store(sdkStatusInitializing)
	}
	return client
}

func TestGetConfigWithTarget(t *testing.T) {
	logger := logging.NewLogger(nil)

	t.Run("returns config when evaluation succeeds", func(t *testing.T) {
		configStr := `{"color":"blue","size":"large"}`
		mockEval := &mockEvaluator{
			result: &evaluator.Result{
				Treatment: "on",
				Config:    &configStr,
			},
		}

		client := createTestClient(true, nil, logger, mockEval)

		target := &Target{
			Key: Key{
				MatchingKey: "user-123",
			},
			Attributes: map[string]interface{}{
				"plan": "premium",
			},
		}

		cfg := client.GetConfig("test-config", target, nil)

		if cfg.Variant() != "on" {
			t.Errorf("expected variant 'on', got '%s'", cfg.Variant())
		}

		value := cfg.Value()
		if value["color"] != "blue" {
			t.Errorf("expected color 'blue', got '%v'", value["color"])
		}

		if value["size"] != "large" {
			t.Errorf("expected size 'large', got '%v'", value["size"])
		}
	})

	t.Run("handles bucketing key", func(t *testing.T) {
		configStr := `{}`
		mockEval := &mockEvaluator{
			result: &evaluator.Result{
				Treatment: "on",
				Config:    &configStr,
			},
		}

		client := createTestClient(true, nil, logger, mockEval)

		bucketingKey := "bucket-456"
		target := &Target{
			Key: Key{
				MatchingKey:  "user-123",
				BucketingKey: &bucketingKey,
			},
		}

		cfg := client.GetConfig("test-config", target, nil)

		// Should successfully evaluate with bucketing key
		if cfg.Variant() != "on" {
			t.Errorf("expected variant 'on', got '%s'", cfg.Variant())
		}
	})

	t.Run("uses matching key as bucketing key when not provided", func(t *testing.T) {
		configStr := `{}`
		mockEval := &mockEvaluator{
			result: &evaluator.Result{
				Treatment: "on",
				Config:    &configStr,
			},
		}

		client := createTestClient(true, nil, logger, mockEval)

		target := &Target{
			Key: Key{
				MatchingKey: "user-123",
			},
		}

		cfg := client.GetConfig("test-config", target, nil)

		if cfg.Variant() != "on" {
			t.Errorf("expected variant 'on', got '%s'", cfg.Variant())
		}
	})
}

func TestGetConfigWithoutTarget(t *testing.T) {
	logger := logging.NewLogger(nil)

	t.Run("returns default config when no target provided", func(t *testing.T) {
		configStr := `{"default":"value"}`
		mockEval := &mockEvaluator{
			result: &evaluator.Result{
				Treatment: "default_treatment",
				Config:    &configStr,
			},
		}

		client := createTestClient(true, nil, logger, mockEval)

		// Set up storage with a config that has the default treatment
		storage := mutexmap.NewMMSplitStorage(flagsets.NewFlagSetFilter(nil))
		storage.Update([]dtos.SplitDTO{
			{
				Name:             "test-config",
				Status:           "ACTIVE",
				DefaultTreatment: "default_treatment",
				Configurations: map[string]string{
					"default_treatment": configStr,
				},
			},
		}, nil, -1)

		client.storages = sdkStorages{
			splits: storage,
		}

		cfg := client.GetConfig("test-config", nil, nil)

		if cfg.Variant() != "default_treatment" {
			t.Errorf("expected variant 'default_treatment', got '%s'", cfg.Variant())
		}

		value := cfg.Value()
		if value["default"] != "value" {
			t.Errorf("expected default 'value', got '%v'", value["default"])
		}
	})
}

func TestGetConfigSDKNotReady(t *testing.T) {
	logger := logging.NewLogger(nil)

	t.Run("returns fallback config when SDK not ready", func(t *testing.T) {
		mockEval := &mockEvaluator{
			result: &evaluator.Result{
				Treatment: "on",
			},
		}

		client := createTestClient(false, nil, logger, mockEval) // SDK not ready

		target := &Target{
			Key: Key{
				MatchingKey: "user-123",
			},
		}

		cfg := client.GetConfig("test-config", target, nil)

		// Should return control with empty config
		if cfg.Variant() != "control" {
			t.Errorf("expected variant 'control', got '%s'", cfg.Variant())
		}

		value := cfg.Value()
		if len(value) != 0 {
			t.Errorf("expected empty config, got %d elements", len(value))
		}
	})
}

func TestGetConfigInvalidInput(t *testing.T) {
	logger := logging.NewLogger(nil)

	t.Run("returns fallback for empty config name", func(t *testing.T) {
		mockEval := &mockEvaluator{}

		client := createTestClient(true, nil, logger, mockEval)

		target := &Target{
			Key: Key{
				MatchingKey: "user-123",
			},
		}

		cfg := client.GetConfig("", target, nil)

		if cfg.Variant() != "control" {
			t.Errorf("expected variant 'control', got '%s'", cfg.Variant())
		}
	})

	t.Run("returns fallback for empty matching key", func(t *testing.T) {
		mockEval := &mockEvaluator{}

		client := createTestClient(true, nil, logger, mockEval)

		target := &Target{
			Key: Key{
				MatchingKey: "", // Empty key
			},
		}

		cfg := client.GetConfig("test-config", target, nil)

		if cfg.Variant() != "control" {
			t.Errorf("expected variant 'control', got '%s'", cfg.Variant())
		}
	})
}

func TestGetConfigEvaluationFailure(t *testing.T) {
	logger := logging.NewLogger(nil)

	t.Run("returns fallback when evaluation returns nil", func(t *testing.T) {
		mockEval := &mockEvaluator{
			result: nil, // Evaluation fails
		}

		client := createTestClient(true, nil, logger, mockEval)

		target := &Target{
			Key: Key{
				MatchingKey: "user-123",
			},
		}

		cfg := client.GetConfig("test-config", target, nil)

		if cfg.Variant() != "control" {
			t.Errorf("expected variant 'control', got '%s'", cfg.Variant())
		}
	})
}

func TestGetConfigFallbackConfigs(t *testing.T) {
	logger := logging.NewLogger(nil)

	t.Run("uses per-flag fallback when available", func(t *testing.T) {
		mockEval := &mockEvaluator{
			result: nil, // Force fallback
		}

		cfg := &settings.ConfigsClientSettings{
			Advanced: settings.AdvancedConfig{
				FallbackConfigs: &settings.FallbackConfigs{
					ByName: map[string]settings.FallbackConfig{
						"test-config": {
							Variant: "fallback_treatment",
							Value:   map[string]interface{}{"fallback": "true"},
						},
					},
				},
			},
		}

		client := createTestClient(true, cfg, logger, mockEval)

		target := &Target{
			Key: Key{
				MatchingKey: "user-123",
			},
		}

		result := client.GetConfig("test-config", target, nil)

		if result.Variant() != "fallback_treatment" {
			t.Errorf("expected variant 'fallback_treatment', got '%s'", result.Variant())
		}

		value := result.Value()
		if value["fallback"] != "true" {
			t.Errorf("expected fallback 'true', got '%v'", value["fallback"])
		}
	})

	t.Run("uses global fallback when per-flag not available", func(t *testing.T) {
		mockEval := &mockEvaluator{
			result: nil, // Force fallback
		}

		cfg := &settings.ConfigsClientSettings{
			Advanced: settings.AdvancedConfig{
				FallbackConfigs: &settings.FallbackConfigs{
					Global: &settings.FallbackConfig{
						Variant: "global_fallback",
						Value:   map[string]interface{}{"global": "true"},
					},
				},
			},
		}

		client := createTestClient(true, cfg, logger, mockEval)

		target := &Target{
			Key: Key{
				MatchingKey: "user-123",
			},
		}

		result := client.GetConfig("other-config", target, nil)

		if result.Variant() != "global_fallback" {
			t.Errorf("expected variant 'global_fallback', got '%s'", result.Variant())
		}

		value := result.Value()
		if value["global"] != "true" {
			t.Errorf("expected global 'true', got '%v'", value["global"])
		}
	})

	t.Run("uses new FallbackConfigs structure with per-config fallback", func(t *testing.T) {
		mockEval := &mockEvaluator{
			result: nil, // Force fallback
		}

		cfg := &settings.ConfigsClientSettings{
			Advanced: settings.AdvancedConfig{
				FallbackConfigs: &settings.FallbackConfigs{
					ByName: map[string]settings.FallbackConfig{
						"my-config": {
							Variant: "custom_variant",
							Value: map[string]interface{}{
								"enabled": true,
								"message": "Custom fallback",
							},
						},
					},
				},
			},
		}

		client := createTestClient(true, cfg, logger, mockEval)

		target := &Target{
			Key: Key{
				MatchingKey: "user-123",
			},
		}

		result := client.GetConfig("my-config", target, nil)

		if result.Variant() != "custom_variant" {
			t.Errorf("expected variant 'custom_variant', got '%s'", result.Variant())
		}

		value := result.Value()
		if value["enabled"] != true {
			t.Errorf("expected enabled 'true', got '%v'", value["enabled"])
		}

		if value["message"] != "Custom fallback" {
			t.Errorf("expected message 'Custom fallback', got '%v'", value["message"])
		}
	})

	t.Run("uses new FallbackConfigs structure with global fallback", func(t *testing.T) {
		mockEval := &mockEvaluator{
			result: nil, // Force fallback
		}

		cfg := &settings.ConfigsClientSettings{
			Advanced: settings.AdvancedConfig{
				FallbackConfigs: &settings.FallbackConfigs{
					Global: &settings.FallbackConfig{
						Variant: "global_variant",
						Value: map[string]interface{}{
							"default": "fallback",
						},
					},
				},
			},
		}

		client := createTestClient(true, cfg, logger, mockEval)

		target := &Target{
			Key: Key{
				MatchingKey: "user-123",
			},
		}

		result := client.GetConfig("any-config", target, nil)

		if result.Variant() != "global_variant" {
			t.Errorf("expected variant 'global_variant', got '%s'", result.Variant())
		}

		value := result.Value()
		if value["default"] != "fallback" {
			t.Errorf("expected default 'fallback', got '%v'", value["default"])
		}
	})

	t.Run("returns control with empty object when no fallback", func(t *testing.T) {
		mockEval := &mockEvaluator{
			result: nil, // Force fallback
		}

		cfg := &settings.ConfigsClientSettings{
			Advanced: settings.AdvancedConfig{
				FallbackConfigs: nil, // No fallback configured
			},
		}

		client := createTestClient(true, cfg, logger, mockEval)

		target := &Target{
			Key: Key{
				MatchingKey: "user-123",
			},
		}

		result := client.GetConfig("test-config", target, nil)

		if result.Variant() != "control" {
			t.Errorf("expected variant 'control', got '%s'", result.Variant())
		}

		value := result.Value()
		if len(value) != 0 {
			t.Errorf("expected empty config, got %d elements", len(value))
		}
	})
}

func TestGetConfigInvalidJSON(t *testing.T) {
	logger := logging.NewLogger(nil)

	t.Run("handles invalid JSON in config", func(t *testing.T) {
		invalidJSON := `{invalid json}`
		mockEval := &mockEvaluator{
			result: &evaluator.Result{
				Treatment: "on",
				Config:    &invalidJSON,
			},
		}

		client := createTestClient(true, nil, logger, mockEval)

		target := &Target{
			Key: Key{
				MatchingKey: "user-123",
			},
		}

		cfg := client.GetConfig("test-config", target, nil)

		// Should still return the variant
		if cfg.Variant() != "on" {
			t.Errorf("expected variant 'on', got '%s'", cfg.Variant())
		}

		// But config should be empty
		value := cfg.Value()
		if len(value) != 0 {
			t.Errorf("expected empty config for invalid JSON, got %d elements", len(value))
		}
	})

	t.Run("handles empty config string", func(t *testing.T) {
		emptyStr := ""
		mockEval := &mockEvaluator{
			result: &evaluator.Result{
				Treatment: "on",
				Config:    &emptyStr,
			},
		}

		client := createTestClient(true, nil, logger, mockEval)

		target := &Target{
			Key: Key{
				MatchingKey: "user-123",
			},
		}

		cfg := client.GetConfig("test-config", target, nil)

		if cfg.Variant() != "on" {
			t.Errorf("expected variant 'on', got '%s'", cfg.Variant())
		}

		value := cfg.Value()
		if len(value) != 0 {
			t.Errorf("expected empty config, got %d elements", len(value))
		}
	})

	t.Run("handles nil config string", func(t *testing.T) {
		mockEval := &mockEvaluator{
			result: &evaluator.Result{
				Treatment: "on",
				Config:    nil,
			},
		}

		client := createTestClient(true, nil, logger, mockEval)

		target := &Target{
			Key: Key{
				MatchingKey: "user-123",
			},
		}

		cfg := client.GetConfig("test-config", target, nil)

		if cfg.Variant() != "on" {
			t.Errorf("expected variant 'on', got '%s'", cfg.Variant())
		}

		value := cfg.Value()
		if len(value) != 0 {
			t.Errorf("expected empty config, got %d elements", len(value))
		}
	})
}

func TestParseConfigFromResult(t *testing.T) {
	logger := logging.NewLogger(nil)
	client := &ConfigsClient{
		logger: logger,
	}

	t.Run("parses valid JSON", func(t *testing.T) {
		configStr := `{"key":"value","number":42}`
		result := client.parseConfigFromResult(&configStr)

		if len(result) != 2 {
			t.Errorf("expected 2 elements, got %d", len(result))
		}

		if result["key"] != "value" {
			t.Errorf("expected 'value', got '%v'", result["key"])
		}
	})

	t.Run("returns empty map for nil config", func(t *testing.T) {
		result := client.parseConfigFromResult(nil)

		if result == nil {
			t.Fatal("expected empty map, got nil")
		}

		if len(result) != 0 {
			t.Errorf("expected empty map, got %d elements", len(result))
		}
	})

	t.Run("returns empty map for empty string", func(t *testing.T) {
		emptyStr := ""
		result := client.parseConfigFromResult(&emptyStr)

		if result == nil {
			t.Fatal("expected empty map, got nil")
		}

		if len(result) != 0 {
			t.Errorf("expected empty map, got %d elements", len(result))
		}
	})

	t.Run("returns empty map for invalid JSON", func(t *testing.T) {
		invalidJSON := `{not valid}`
		result := client.parseConfigFromResult(&invalidJSON)

		if result == nil {
			t.Fatal("expected empty map, got nil")
		}

		if len(result) != 0 {
			t.Errorf("expected empty map, got %d elements", len(result))
		}
	})
}

// Mock sync manager for testing Destroy
type mockSyncManager struct {
	stopCalled bool
}

func (m *mockSyncManager) Stop() {
	m.stopCalled = true
}

func (m *mockSyncManager) Start() {}

func (m *mockSyncManager) IsRunning() bool {
	return true
}

func (m *mockSyncManager) StartBGSync(readyChannel chan int, retryEnabled bool, onReadyCallback func()) error {
	return nil
}

// Mock telemetry storage for testing Destroy
type mockTelemetryStorage struct {
	sessionLength int64
}

func (m *mockTelemetryStorage) RecordSessionLength(sessionLength int64) {
	m.sessionLength = sessionLength
}

func (m *mockTelemetryStorage) AddTag(tag string)                                        {}
func (m *mockTelemetryStorage) RecordImpressionsStats(dataType int, count int64)         {}
func (m *mockTelemetryStorage) RecordEventsStats(dataType int, count int64)              {}
func (m *mockTelemetryStorage) RecordSuccessfulSync(resource int, when time.Time)        {}
func (m *mockTelemetryStorage) RecordSyncError(resource int, status int)                 {}
func (m *mockTelemetryStorage) RecordSyncLatency(resource int, latency time.Duration)    {}
func (m *mockTelemetryStorage) RecordAuthRejections()                                    {}
func (m *mockTelemetryStorage) RecordTokenRefreshes()                                    {}
func (m *mockTelemetryStorage) RecordStreamingEvent(streamingEvent *dtos.StreamingEvent) {}
func (m *mockTelemetryStorage) RecordUpdatesFromSSE(updateType int)                      {}

func TestDestroy(t *testing.T) {
	logger := logging.NewLogger(nil)

	t.Run("sets status to destroyed", func(t *testing.T) {
		mockSync := &mockSyncManager{}
		client := &ConfigsClient{
			logger:      logger,
			apikey:      "test-key",
			startTime:   time.Now().UTC(),
			syncManager: mockSync,
			storages:    sdkStorages{},
		}
		client.status.Store(sdkStatusReady)

		client.Destroy()

		if !client.IsDestroyed() {
			t.Error("expected IsDestroyed() to return true")
		}

		if client.status.Load() != sdkStatusDestroyed {
			t.Errorf("expected status sdkStatusDestroyed, got %v", client.status.Load())
		}
	})

	t.Run("calls sync manager Stop", func(t *testing.T) {
		mockSync := &mockSyncManager{}
		client := &ConfigsClient{
			logger:      logger,
			apikey:      "test-key",
			startTime:   time.Now().UTC(),
			syncManager: mockSync,
			storages:    sdkStorages{},
		}
		client.status.Store(sdkStatusReady)

		client.Destroy()

		if !mockSync.stopCalled {
			t.Error("expected syncManager.Stop() to be called")
		}
	})

	t.Run("records session length telemetry", func(t *testing.T) {
		mockSync := &mockSyncManager{}
		mockTelemetry := &mockTelemetryStorage{}
		startTime := time.Now().UTC().Add(-5 * time.Minute) // 5 minutes ago

		client := &ConfigsClient{
			logger:      logger,
			apikey:      "test-key",
			startTime:   startTime,
			syncManager: mockSync,
			storages: sdkStorages{
				runtimeTelemetry: mockTelemetry,
			},
		}
		client.status.Store(sdkStatusReady)

		client.Destroy()

		if mockTelemetry.sessionLength == 0 {
			t.Error("expected session length to be recorded")
		}

		// Session length should be approximately 5 minutes (300000 milliseconds)
		// Allow some tolerance for test execution time
		expectedMin := int64(299000) // 4 minutes 59 seconds
		expectedMax := int64(310000) // 5 minutes 10 seconds

		if mockTelemetry.sessionLength < expectedMin || mockTelemetry.sessionLength > expectedMax {
			t.Errorf("expected session length around 300000ms, got %d ms", mockTelemetry.sessionLength)
		}
	})

	t.Run("handles nil telemetry storage gracefully", func(t *testing.T) {
		mockSync := &mockSyncManager{}
		client := &ConfigsClient{
			logger:      logger,
			apikey:      "test-key",
			startTime:   time.Now().UTC(),
			syncManager: mockSync,
			storages: sdkStorages{
				runtimeTelemetry: nil, // nil telemetry
			},
		}
		client.status.Store(sdkStatusReady)

		// Should not panic
		client.Destroy()

		if !client.IsDestroyed() {
			t.Error("expected IsDestroyed() to return true")
		}
	})

	t.Run("is idempotent - calling Destroy multiple times is safe", func(t *testing.T) {
		mockSync := &mockSyncManager{}
		mockTelemetry := &mockTelemetryStorage{}
		startTime := time.Now().UTC().Add(-1 * time.Second) // 1 second ago

		client := &ConfigsClient{
			logger:      logger,
			apikey:      "test-key",
			startTime:   startTime,
			syncManager: mockSync,
			storages: sdkStorages{
				runtimeTelemetry: mockTelemetry,
			},
		}
		client.status.Store(sdkStatusReady)

		// Call Destroy multiple times - should not panic or error
		client.Destroy()

		if !client.IsDestroyed() {
			t.Error("expected IsDestroyed() to return true after first Destroy call")
		}

		if mockTelemetry.sessionLength == 0 {
			t.Error("expected session length to be recorded on first call")
		}

		// Call Destroy again
		client.Destroy()

		// Should still be destroyed
		if !client.IsDestroyed() {
			t.Error("expected IsDestroyed() to return true after second Destroy call")
		}

		// Telemetry is recorded again with updated session length
		if mockTelemetry.sessionLength == 0 {
			t.Error("expected session length to be recorded on second call")
		}
	})

	t.Run("IsDestroyed returns false before Destroy is called", func(t *testing.T) {
		mockSync := &mockSyncManager{}
		client := &ConfigsClient{
			logger:      logger,
			apikey:      "test-key",
			startTime:   time.Now().UTC(),
			syncManager: mockSync,
			storages:    sdkStorages{},
		}
		client.status.Store(sdkStatusReady)

		if client.IsDestroyed() {
			t.Error("expected IsDestroyed() to return false before Destroy is called")
		}

		client.Destroy()

		if !client.IsDestroyed() {
			t.Error("expected IsDestroyed() to return true after Destroy is called")
		}
	})
}

// Mock impression storage for testing
type mockImpressionStorage struct {
	impressions []dtos.Impression
}

func (m *mockImpressionStorage) LogImpressions(impressions []dtos.Impression) error {
	if m.impressions == nil {
		m.impressions = make([]dtos.Impression, 0)
	}
	m.impressions = append(m.impressions, impressions...)
	return nil
}

// Mock impression manager for testing
type mockImpressionManager struct {
	processedImpressions []*dtos.Impression
}

func (m *mockImpressionManager) ProcessSingle(impression *dtos.Impression) bool {
	if m.processedImpressions == nil {
		m.processedImpressions = make([]*dtos.Impression, 0)
	}
	m.processedImpressions = append(m.processedImpressions, impression)
	return true
}

func (m *mockImpressionManager) ProcessImpressions(impressions []dtos.Impression) ([]dtos.Impression, []dtos.Impression) {
	return impressions, nil
}

func (m *mockImpressionManager) Process(impressions []dtos.Impression, listenerEnabled bool) ([]dtos.Impression, []dtos.Impression) {
	return impressions, nil
}

func TestImpressionRecording(t *testing.T) {
	logger := logging.NewLogger(nil)

	t.Run("records impression on successful evaluation", func(t *testing.T) {
		configStr := `{"color":"blue"}`
		mockEval := &mockEvaluator{
			result: &evaluator.Result{
				Treatment:         "on",
				Label:             "targeting rule 1",
				SplitChangeNumber: 123456789,
				Config:            &configStr,
			},
		}

		mockImpManager := &mockImpressionManager{}
		mockImpStorage := &mockImpressionStorage{}
		client := &ConfigsClient{
			logger:            logger,
			evaluator:         mockEval,
			impressionManager: mockImpManager,
			storages: sdkStorages{
				impressions: mockImpStorage,
			},
		}
		client.status.Store(sdkStatusReady)

		target := &Target{
			Key: Key{
				MatchingKey: "user-123",
			},
		}

		client.GetConfig("test-config", target, nil)

		// Verify impression was recorded
		if len(mockImpManager.processedImpressions) != 1 {
			t.Fatalf("expected 1 impression, got %d", len(mockImpManager.processedImpressions))
		}

		imp := mockImpManager.processedImpressions[0]

		if imp.KeyName != "user-123" {
			t.Errorf("expected KeyName 'user-123', got '%s'", imp.KeyName)
		}

		if imp.DefinitionName != "test-config" {
			t.Errorf("expected DefinitionName 'test-config', got '%s'", imp.DefinitionName)
		}

		if imp.Treatment != "on" {
			t.Errorf("expected Treatment 'on', got '%s'", imp.Treatment)
		}

		if imp.Label != "targeting rule 1" {
			t.Errorf("expected Label 'targeting rule 1', got '%s'", imp.Label)
		}

		if imp.ChangeNumber != 123456789 {
			t.Errorf("expected ChangeNumber 123456789, got %d", imp.ChangeNumber)
		}

		if imp.EntityType != "config" {
			t.Errorf("expected EntityType 'config', got '%s'", imp.EntityType)
		}

		if imp.Time == 0 {
			t.Error("expected Time to be set")
		}
	})

	t.Run("records impression with bucketing key", func(t *testing.T) {
		configStr := `{"enabled":true}`
		bucketingKey := "bucket-key-123"
		mockEval := &mockEvaluator{
			result: &evaluator.Result{
				Treatment:         "variant-a",
				Label:             "rule 2",
				SplitChangeNumber: 987654321,
				Config:            &configStr,
			},
		}

		mockImpManager := &mockImpressionManager{}
		mockImpStorage := &mockImpressionStorage{}
		client := &ConfigsClient{
			logger:            logger,
			evaluator:         mockEval,
			impressionManager: mockImpManager,
			storages: sdkStorages{
				impressions: mockImpStorage,
			},
		}
		client.status.Store(sdkStatusReady)

		target := &Target{
			Key: Key{
				MatchingKey:  "user-456",
				BucketingKey: &bucketingKey,
			},
		}

		client.GetConfig("payment-config", target, nil)

		if len(mockImpManager.processedImpressions) != 1 {
			t.Fatalf("expected 1 impression, got %d", len(mockImpManager.processedImpressions))
		}

		imp := mockImpManager.processedImpressions[0]

		if imp.KeyName != "user-456" {
			t.Errorf("expected KeyName 'user-456', got '%s'", imp.KeyName)
		}

		if imp.BucketingKey != "bucket-key-123" {
			t.Errorf("expected BucketingKey 'bucket-key-123', got '%s'", imp.BucketingKey)
		}

		if imp.EntityType != "config" {
			t.Errorf("expected EntityType 'config', got '%s'", imp.EntityType)
		}
	})

	t.Run("records impression with properties", func(t *testing.T) {
		configStr := `{"theme":"dark"}`
		mockEval := &mockEvaluator{
			result: &evaluator.Result{
				Treatment:         "premium",
				Label:             "default rule",
				SplitChangeNumber: 555555555,
				Config:            &configStr,
			},
		}

		mockImpManager := &mockImpressionManager{}
		mockImpStorage := &mockImpressionStorage{}
		client := &ConfigsClient{
			logger:            logger,
			evaluator:         mockEval,
			impressionManager: mockImpManager,
			storages: sdkStorages{
				impressions: mockImpStorage,
			},
		}
		client.status.Store(sdkStatusReady)

		target := &Target{
			Key: Key{
				MatchingKey: "user-789",
			},
		}

		evalOptions := &EvaluationOptions{
			Properties: map[string]interface{}{
				"plan":     "enterprise",
				"seats":    100,
				"discount": true,
			},
		}

		client.GetConfig("feature-config", target, evalOptions)

		if len(mockImpManager.processedImpressions) != 1 {
			t.Fatalf("expected 1 impression, got %d", len(mockImpManager.processedImpressions))
		}

		imp := mockImpManager.processedImpressions[0]

		if imp.Properties == "" {
			t.Error("expected Properties to be set")
		}

		// Properties should be JSON serialized
		if imp.Properties != `{"discount":true,"plan":"enterprise","seats":100}` {
			t.Errorf("unexpected Properties: %s", imp.Properties)
		}
	})

	t.Run("does not record impression when evaluation fails", func(t *testing.T) {
		mockEval := &mockEvaluator{
			result: nil, // Evaluation failed
		}

		mockImpManager := &mockImpressionManager{}
		mockImpStorage := &mockImpressionStorage{}
		client := &ConfigsClient{
			logger:            logger,
			evaluator:         mockEval,
			impressionManager: mockImpManager,
			storages: sdkStorages{
				impressions: mockImpStorage,
			},
		}
		client.status.Store(sdkStatusReady)

		target := &Target{
			Key: Key{
				MatchingKey: "user-999",
			},
		}

		client.GetConfig("failed-config", target, nil)

		// No impression should be recorded for failed evaluation
		if len(mockImpManager.processedImpressions) != 0 {
			t.Errorf("expected 0 impressions for failed evaluation, got %d", len(mockImpManager.processedImpressions))
		}
	})

	t.Run("records 'not ready' impression when SDK not ready and target provided", func(t *testing.T) {
		mockImpManager := &mockImpressionManager{}
		client := &ConfigsClient{
			logger:            logger,
			evaluator:         &mockEvaluator{},
			impressionManager: mockImpManager,
			storages:          sdkStorages{impressions: &mockImpressionStorage{}},
		}
		client.status.Store(sdkStatusInitializing) // Not ready

		target := &Target{Key: Key{MatchingKey: "user-abc"}}

		config := client.GetConfig("test-config", target, nil)

		if config.Variant() != "control" {
			t.Errorf("expected control variant, got %s", config.Variant())
		}
		if len(mockImpManager.processedImpressions) != 1 {
			t.Fatalf("expected 1 impression when SDK not ready, got %d", len(mockImpManager.processedImpressions))
		}
		imp := mockImpManager.processedImpressions[0]
		if imp.Label != "not ready" || imp.Treatment != "control" || imp.KeyName != "user-abc" {
			t.Errorf("unexpected impression: %+v", imp)
		}
	})

	t.Run("does not record impression when SDK not ready and no target", func(t *testing.T) {
		mockImpManager := &mockImpressionManager{}
		client := &ConfigsClient{
			logger:            logger,
			evaluator:         &mockEvaluator{},
			impressionManager: mockImpManager,
		}
		client.status.Store(sdkStatusInitializing) // Not ready

		client.GetConfig("test-config", nil, nil)

		if len(mockImpManager.processedImpressions) != 0 {
			t.Errorf("expected 0 impressions without target, got %d", len(mockImpManager.processedImpressions))
		}
	})

	t.Run("does not record impression when SDK not ready and config name is empty", func(t *testing.T) {
		mockImpManager := &mockImpressionManager{}
		client := &ConfigsClient{
			logger:            logger,
			evaluator:         &mockEvaluator{},
			impressionManager: mockImpManager,
			storages:          sdkStorages{impressions: &mockImpressionStorage{}},
		}
		client.status.Store(sdkStatusInitializing) // Not ready

		client.GetConfig("", &Target{Key: Key{MatchingKey: "user-abc"}}, nil)

		if len(mockImpManager.processedImpressions) != 0 {
			t.Errorf("expected 0 impressions for empty config name, got %d", len(mockImpManager.processedImpressions))
		}
	})

	t.Run("handles nil impression manager gracefully", func(t *testing.T) {
		configStr := `{"test":"value"}`
		mockEval := &mockEvaluator{
			result: &evaluator.Result{
				Treatment:         "variant",
				Label:             "label",
				SplitChangeNumber: 222222222,
				Config:            &configStr,
			},
		}

		client := &ConfigsClient{
			logger:            logger,
			evaluator:         mockEval,
			impressionManager: nil, // nil impression manager
		}
		client.status.Store(sdkStatusReady)

		target := &Target{
			Key: Key{
				MatchingKey: "user-def",
			},
		}

		// Should not panic
		config := client.GetConfig("test-config", target, nil)

		if config.Variant() != "variant" {
			t.Errorf("expected variant 'variant', got '%s'", config.Variant())
		}
	})

	t.Run("records impressions for multiple GetConfig calls", func(t *testing.T) {
		configStr := `{"data":"test"}`
		mockEval := &mockEvaluator{
			result: &evaluator.Result{
				Treatment:         "treatment-x",
				Label:             "rule-x",
				SplitChangeNumber: 333333333,
				Config:            &configStr,
			},
		}

		mockImpManager := &mockImpressionManager{}
		mockImpStorage := &mockImpressionStorage{}
		client := &ConfigsClient{
			logger:            logger,
			evaluator:         mockEval,
			impressionManager: mockImpManager,
			storages: sdkStorages{
				impressions: mockImpStorage,
			},
		}
		client.status.Store(sdkStatusReady)

		target := &Target{
			Key: Key{
				MatchingKey: "user-multi",
			},
		}

		// Call GetConfig multiple times
		client.GetConfig("config-1", target, nil)
		client.GetConfig("config-2", target, nil)
		client.GetConfig("config-3", target, nil)

		// Should have recorded 3 impressions
		if len(mockImpManager.processedImpressions) != 3 {
			t.Fatalf("expected 3 impressions, got %d", len(mockImpManager.processedImpressions))
		}

		// Verify each has correct feature name
		if mockImpManager.processedImpressions[0].DefinitionName != "config-1" {
			t.Errorf("expected first FeatureName 'config-1', got '%s'", mockImpManager.processedImpressions[0].DefinitionName)
		}
		if mockImpManager.processedImpressions[1].DefinitionName != "config-2" {
			t.Errorf("expected second FeatureName 'config-2', got '%s'", mockImpManager.processedImpressions[1].DefinitionName)
		}
		if mockImpManager.processedImpressions[2].DefinitionName != "config-3" {
			t.Errorf("expected third FeatureName 'config-3', got '%s'", mockImpManager.processedImpressions[2].DefinitionName)
		}

		// All should have EntityType "config"
		for i, imp := range mockImpManager.processedImpressions {
			if imp.EntityType != "config" {
				t.Errorf("impression %d: expected EntityType 'config', got '%s'", i, imp.EntityType)
			}
		}
	})
}

func TestGetConfigAfterDestroy(t *testing.T) {
	logger := logging.NewLogger(nil)

	t.Run("returns fallback config after destroy", func(t *testing.T) {
		mockEval := &mockEvaluator{
			result: &evaluator.Result{
				Treatment: "on",
			},
		}

		// Create client with fallback configs to verify the fallback is returned instead of the evaluation
		cfg := &settings.ConfigsClientSettings{
			Advanced: settings.AdvancedConfig{
				FallbackConfigs: &settings.FallbackConfigs{
					ByName: map[string]settings.FallbackConfig{
						"test-config": {
							Variant: "fallback_variant",
							Value: map[string]interface{}{
								"fallback": "value",
							},
						},
					},
				},
			},
		}

		client := createTestClient(true, cfg, logger, mockEval)

		// Set up storage
		storage := mutexmap.NewMMSplitStorage(flagsets.NewFlagSetFilter(nil))
		storage.Update([]dtos.SplitDTO{
			{
				Name:             "test-config",
				Status:           "ACTIVE",
				DefaultTreatment: "on",
				Configurations: map[string]string{
					"on": `{"color":"blue"}`,
				},
			},
		}, nil, -1)
		client.storages = sdkStorages{splits: storage}

		// Destroy the client
		client.Destroy()

		// GetConfig should return the fallback config
		target := &Target{
			Key: Key{
				MatchingKey: "user-123",
			},
		}
		result := client.GetConfig("test-config", target, nil)

		if result.Variant() != "fallback_variant" {
			t.Errorf("expected variant 'fallback_variant' after destroy, got '%s'", result.Variant())
		}

		if result.Value()["fallback"] != "value" {
			t.Errorf("expected fallback value after destroy, got %v", result.Value())
		}
	})

	t.Run("returns control for environment-level config after destroy", func(t *testing.T) {
		mockEval := &mockEvaluator{}
		client := createTestClient(true, nil, logger, mockEval)

		// Set up storage
		storage := mutexmap.NewMMSplitStorage(flagsets.NewFlagSetFilter(nil))
		storage.Update([]dtos.SplitDTO{
			{
				Name:             "test-config",
				Status:           "ACTIVE",
				DefaultTreatment: "default_variant",
				Configurations: map[string]string{
					"default_variant": `{"key":"value"}`,
				},
			},
		}, nil, -1)
		client.storages = sdkStorages{splits: storage}

		// Destroy the client
		client.Destroy()

		// GetConfig without target should return control
		result := client.GetConfig("test-config", nil, nil)

		if result.Variant() != "control" {
			t.Errorf("expected variant 'control' after destroy, got '%s'", result.Variant())
		}

		if len(result.Value()) != 0 {
			t.Errorf("expected empty value after destroy, got %v", result.Value())
		}
	})
}

func TestTrackAfterDestroy(t *testing.T) {
	logger := logging.NewLogger(nil)

	t.Run("returns false after destroy", func(t *testing.T) {
		mockEval := &mockEvaluator{}
		client := createTestClient(true, nil, logger, mockEval)

		// Destroy the client
		client.Destroy()

		// Track should return false
		value := 123.45
		result := client.Track("user-123", "user", "test-event", &value, map[string]interface{}{
			"prop": "value",
		})

		if result {
			t.Error("expected Track to return false after destroy")
		}
	})
}

func TestConfigType(t *testing.T) {
	logger := logging.NewLogger(nil)

	// newClientWithSplits builds a test client whose split storage is seeded with the given
	// definitions, so configType can read type/subtype back from storage.
	newClientWithSplits := func(defs ...dtos.SplitDTO) *ConfigsClient {
		client := createTestClient(true, nil, logger, &mockEvaluator{})
		store := mutexmap.NewMMSplitStorage(flagsets.NewFlagSetFilter([]string{}))
		store.Update(defs, nil, 1)
		client.storages.splits = store
		return client
	}

	t.Run("returns type/subtype for a known AI config", func(t *testing.T) {
		client := newClientWithSplits(dtos.SplitDTO{
			Name:    "ai-config",
			Status:  "ACTIVE",
			Type:    string(localDtos.ConfigTypeAI),
			Subtype: string(localDtos.ConfigSubtypeLLMCall),
		})

		info := client.configType("ai-config")
		if info.Type != localDtos.ConfigTypeAI {
			t.Errorf("expected type %q, got %q", localDtos.ConfigTypeAI, info.Type)
		}
		if info.Subtype != localDtos.ConfigSubtypeLLMCall {
			t.Errorf("expected subtype %q, got %q", localDtos.ConfigSubtypeLLMCall, info.Subtype)
		}
	})

	t.Run("standard config (empty type) reports standard", func(t *testing.T) {
		client := newClientWithSplits(dtos.SplitDTO{Name: "std", Status: "ACTIVE"})

		info := client.configType("std")
		if info.Type != localDtos.ConfigTypeStandard {
			t.Errorf("expected type %q, got %q", localDtos.ConfigTypeStandard, info.Type)
		}
		if info.Subtype != "" {
			t.Errorf("expected empty subtype, got %q", info.Subtype)
		}
	})

	t.Run("defaults to standard for a name not in storage", func(t *testing.T) {
		client := newClientWithSplits()

		info := client.configType("never-seen")
		if info.Type != localDtos.ConfigTypeStandard {
			t.Errorf("expected type %q, got %q", localDtos.ConfigTypeStandard, info.Type)
		}
	})

	t.Run("defaults to standard when no storage is wired", func(t *testing.T) {
		client := createTestClient(true, nil, logger, &mockEvaluator{})
		// client.storages.splits left nil

		info := client.configType("anything")
		if info.Type != localDtos.ConfigTypeStandard {
			t.Errorf("expected type %q, got %q", localDtos.ConfigTypeStandard, info.Type)
		}
	})
}
