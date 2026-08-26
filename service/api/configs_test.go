package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/splitio/go-configs-client/auth"
	localDtos "github.com/splitio/go-configs-client/dtos"
	"github.com/splitio/go-split-commons/v10/conf"
	"github.com/splitio/go-split-commons/v10/dtos"
	"github.com/splitio/go-split-commons/v10/service"
	"github.com/splitio/go-toolkit/v5/logging"
)

// mockAuthProvider is a simple mock for testing
type mockAuthProvider struct {
	credential *auth.JwtCredential
	err        error
}

func (m *mockAuthProvider) Credential() (*auth.JwtCredential, error) {
	if m.err != nil {
		return nil, m.err
	}
	if m.credential == nil {
		// Return a default valid credential
		return &auth.JwtCredential{
			Token:            "test-jwt-token",
			ExpiresAt:        time.Now().Unix() + 3600,
			PushEnabled:      false,
			ConnDelaySeconds: 60,
		}, nil
	}
	return m.credential, nil
}

func (m *mockAuthProvider) Invalidate() {
	// No-op for mock
}

func (m *mockAuthProvider) Stop() {
	// No-op for mock
}

func TestHTTPConfigsFetcherFetch(t *testing.T) {
	logger := logging.NewLogger(nil)

	t.Run("successfully fetches and converts configs", func(t *testing.T) {
		// Mock server
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Verify request
			if r.Method != "GET" {
				t.Errorf("expected GET request, got %s", r.Method)
			}

			if r.Header.Get("Authorization") != "Bearer test-jwt-token" {
				t.Errorf("unexpected Authorization header: %s", r.Header.Get("Authorization"))
			}

			// Return mock response
			response := `{
				"configs": {
					"updated": [
						{
							"identifier": "test-config",
							"changeNumber": 1234567890,
							"default": "off",
							"variants": {
								"on": {"color": "blue"},
								"off": {"color": "red"}
							}
						}
					],
					"since": 0,
					"till": 1234567890
				}
			}`

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, response)
		}))
		defer server.Close()

		// Create fetcher
		cfg := conf.AdvancedConfig{
			SdkURL: server.URL,
		}
		metadata := dtos.Metadata{
			SDKVersion: "GoConfigs-1.0.0",
		}
		mockAuth := &mockAuthProvider{}
		fetcher := NewHTTPConfigsFetcher(
			"test-api-key",
			cfg,
			logger,
			metadata,
			mockAuth,
		)

		// Create request params
		params := service.MakeFlagRequestParams().WithChangeNumber(0)

		// Fetch configs
		result, err := fetcher.Fetch(params)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// Verify result
		if result == nil {
			t.Fatal("expected non-nil result")
		}

		splits := result.FeatureFlags()
		if len(splits) != 1 {
			t.Fatalf("expected 1 split, got %d", len(splits))
		}

		split := splits[0]
		if split.Name != "test-config" {
			t.Errorf("expected name 'test-config', got '%s'", split.Name)
		}

		if split.DefaultTreatment != "off" {
			t.Errorf("expected default treatment 'off', got '%s'", split.DefaultTreatment)
		}

		if len(split.Configurations) != 2 {
			t.Errorf("expected 2 configurations, got %d", len(split.Configurations))
		}

		if result.FFSince() != 0 {
			t.Errorf("expected since 0, got %d", result.FFSince())
		}

		if result.FFTill() != 1234567890 {
			t.Errorf("expected till 1234567890, got %d", result.FFTill())
		}
	})

	t.Run("handles API error response", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			io.WriteString(w, "Internal Server Error")
		}))
		defer server.Close()

		cfg := conf.AdvancedConfig{
			SdkURL: server.URL,
		}
		metadata := dtos.Metadata{
			SDKVersion: "GoConfigs-1.0.0",
		}
		mockAuth := &mockAuthProvider{}
		fetcher := NewHTTPConfigsFetcher(
			"test-api-key",
			cfg,
			logger,
			metadata,
			mockAuth,
		)

		params := service.MakeFlagRequestParams().WithChangeNumber(0)
		_, err := fetcher.Fetch(params)
		if err == nil {
			t.Error("expected error for non-200 status")
		}
	})

	t.Run("handles invalid JSON response", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, "{invalid json}")
		}))
		defer server.Close()

		cfg := conf.AdvancedConfig{
			SdkURL: server.URL,
		}
		metadata := dtos.Metadata{
			SDKVersion: "GoConfigs-1.0.0",
		}
		mockAuth := &mockAuthProvider{}
		fetcher := NewHTTPConfigsFetcher(
			"test-api-key",
			cfg,
			logger,
			metadata,
			mockAuth,
		)

		params := service.MakeFlagRequestParams().WithChangeNumber(0)
		_, err := fetcher.Fetch(params)
		if err == nil {
			t.Error("expected error for invalid JSON")
		}
	})

	t.Run("handles empty configs response", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			response := `{
				"configs": {
					"updated": [],
					"since": 0,
					"till": 1111111111
				}
			}`

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, response)
		}))
		defer server.Close()

		cfg := conf.AdvancedConfig{
			SdkURL: server.URL,
		}
		metadata := dtos.Metadata{
			SDKVersion: "GoConfigs-1.0.0",
		}
		mockAuth := &mockAuthProvider{}
		fetcher := NewHTTPConfigsFetcher(
			"test-api-key",
			cfg,
			logger,
			metadata,
			mockAuth,
		)

		params := service.MakeFlagRequestParams().WithChangeNumber(0)
		result, err := fetcher.Fetch(params)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if len(result.FeatureFlags()) != 0 {
			t.Errorf("expected 0 splits, got %d", len(result.FeatureFlags()))
		}

		if result.FFTill() != 1111111111 {
			t.Errorf("expected till 1111111111, got %d", result.FFTill())
		}
	})

	t.Run("continues processing on individual config conversion error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			response := `{
				"configs": {
					"updated": [
						{
							"identifier": "valid-config",
							"changeNumber": 1234567890,
							"default": "off",
							"variants": {
								"on": {},
								"off": {}
							}
						},
						{
							"identifier": "",
							"changeNumber": 1234567890,
							"default": "off",
							"variants": {}
						}
					],
					"since": 0,
					"till": 1234567890
				}
			}`

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, response)
		}))
		defer server.Close()

		cfg := conf.AdvancedConfig{
			SdkURL: server.URL,
		}
		metadata := dtos.Metadata{
			SDKVersion: "GoConfigs-1.0.0",
		}
		mockAuth := &mockAuthProvider{}
		fetcher := NewHTTPConfigsFetcher(
			"test-api-key",
			cfg,
			logger,
			metadata,
			mockAuth,
		)

		params := service.MakeFlagRequestParams().WithChangeNumber(0)
		result, err := fetcher.Fetch(params)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// Should have successfully converted the valid config
		splits := result.FeatureFlags()
		if len(splits) != 1 {
			t.Errorf("expected 1 split, got %d", len(splits))
		}

		if splits[0].Name != "valid-config" {
			t.Errorf("expected name 'valid-config', got '%s'", splits[0].Name)
		}
	})

	t.Run("handles nil fetchOptions", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			response := `{
				"configs": {
					"updated": [],
					"since": 0,
					"till": 1111111111
				}
			}`

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, response)
		}))
		defer server.Close()

		cfg := conf.AdvancedConfig{
			SdkURL: server.URL,
		}
		metadata := dtos.Metadata{
			SDKVersion: "GoConfigs-1.0.0",
		}
		mockAuth := &mockAuthProvider{}
		fetcher := NewHTTPConfigsFetcher(
			"test-api-key",
			cfg,
			logger,
			metadata,
			mockAuth,
		)

		// Pass nil fetchOptions
		result, err := fetcher.Fetch(nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if result == nil {
			t.Fatal("expected non-nil result")
		}
	})
}

func TestHTTPConfigsFetcherIsProxy(t *testing.T) {
	logger := logging.NewLogger(nil)
	cfg := conf.AdvancedConfig{
		SdkURL: "https://sdk.split.io",
	}
	metadata := dtos.Metadata{
		SDKVersion: "GoConfigs-1.0.0",
	}
	mockAuth := &mockAuthProvider{}
	fetcher := NewHTTPConfigsFetcher(
		"test-api-key",
		cfg,
		logger,
		metadata,
		mockAuth,
	)

	if fetcher.IsProxy() {
		t.Error("expected IsProxy to return false")
	}
}

func TestConfigsDefinitionsResponse(t *testing.T) {
	t.Run("implements FFResponse interface correctly", func(t *testing.T) {
		response := &ConfigsDefinitionResponse{
			definitions:       []dtos.SplitDTO{},
			ruleBasedSegments: []dtos.RuleBasedSegmentDTO{},
			since:             100,
			till:              200,
			rbSince:           0,
			rbTill:            0,
		}

		if !response.NeedsAnotherFetch() {
			t.Error("expected NeedsAnotherFetch to return true (breaks fetch loop)")
		}

		if response.FFSince() != 100 {
			t.Errorf("expected FFSince 100, got %d", response.FFSince())
		}

		if response.FFTill() != 200 {
			t.Errorf("expected FFTill 200, got %d", response.FFTill())
		}

		if response.RBSince() != 0 {
			t.Errorf("expected RBSince 0, got %d", response.RBSince())
		}

		if response.RBTill() != 0 {
			t.Errorf("expected RBTill 0, got %d", response.RBTill())
		}

		if response.RuleBasedSegments() == nil {
			t.Error("expected non-nil RuleBasedSegments")
		}

		if response.FeatureFlags() == nil {
			t.Error("expected non-nil FeatureFlags")
		}
	})

	t.Run("handles removed configs correctly", func(t *testing.T) {
		logger := logging.NewLogger(nil)

		// Mock server that returns configs with removed list
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" {
				t.Errorf("expected GET request, got %s", r.Method)
			}

			response := `{
				"configs": {
					"type": "configs",
					"updated": [
						{
							"identifier": "active_config",
							"variants": {
								"v1": {"color": "blue"}
							},
							"default": "v1",
							"changeNumber": 100
						}
					],
					"removed": ["archived_config_1", "archived_config_2"],
					"since": 50,
					"till": 100
				}
			}`
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, response)
		}))
		defer server.Close()

		cfg := conf.AdvancedConfig{
			SdkURL: server.URL,
		}
		metadata := dtos.Metadata{
			SDKVersion: "GoConfigs-1.0.0",
		}
		mockAuth := &mockAuthProvider{}
		fetcher := NewHTTPConfigsFetcher(
			"test-api-key",
			cfg,
			logger,
			metadata,
			mockAuth,
		)

		fetchOptions := service.MakeFlagRequestParams().WithChangeNumber(50)
		result, err := fetcher.Fetch(fetchOptions)

		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		definitions := result.FeatureFlags()

		// Should have 3 definitions total: 1 active + 2 archived
		if len(definitions) != 3 {
			t.Fatalf("expected 3 definitions (1 active + 2 archived), got %d", len(definitions))
		}

		// Verify active config
		activeFound := false
		archivedCount := 0
		archivedNames := make(map[string]bool)

		for _, def := range definitions {
			if def.Name == "active_config" {
				activeFound = true
				if def.Status != "ACTIVE" {
					t.Errorf("expected active_config to have status ACTIVE, got %s", def.Status)
				}
			} else if def.Status == "ARCHIVED" {
				archivedCount++
				archivedNames[def.Name] = true
			}
		}

		if !activeFound {
			t.Error("active_config not found in definitions")
		}

		if archivedCount != 2 {
			t.Errorf("expected 2 archived configs, got %d", archivedCount)
		}

		if !archivedNames["archived_config_1"] {
			t.Error("archived_config_1 not found in archived definitions")
		}

		if !archivedNames["archived_config_2"] {
			t.Error("archived_config_2 not found in archived definitions")
		}

		// Verify till/since
		if result.FFTill() != 100 {
			t.Errorf("expected till 100, got %d", result.FFTill())
		}

		if result.FFSince() != 50 {
			t.Errorf("expected since 50, got %d", result.FFSince())
		}
	})

	t.Run("does not include spec version in URL", func(t *testing.T) {
		logger := logging.NewLogger(nil)

		// Mock server that verifies URL query parameters
		var receivedURL string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			receivedURL = r.URL.String()

			// Verify path includes /api/v1/configs
			if !strings.Contains(r.URL.Path, "/api/v1/configs") {
				t.Errorf("URL path should contain '/api/v1/configs', got: %s", r.URL.Path)
			}

			// Verify spec version is NOT in query params
			if r.URL.Query().Get("s") != "" {
				t.Errorf("URL should not contain 's' (spec version) parameter, got: %s", receivedURL)
			}

			// Verify required params ARE present
			if r.URL.Query().Get("since") == "" {
				t.Error("URL should contain 'since' parameter")
			}

			// rbSince should be present (rule-based segments now supported)
			// Note: The synchronizer passes rbSince via FlagRequestParams

			response := `{
				"configs": {
					"type": "configs",
					"updated": [],
					"removed": [],
					"since": -1,
					"till": 0
				}
			}`
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, response)
		}))
		defer server.Close()

		cfg := conf.AdvancedConfig{
			SdkURL: server.URL,
		}
		metadata := dtos.Metadata{
			SDKVersion: "GoConfigs-1.0.0",
		}
		mockAuth := &mockAuthProvider{}
		fetcher := NewHTTPConfigsFetcher(
			"test-api-key",
			cfg,
			logger,
			metadata,
			mockAuth,
		)

		fetchOptions := service.MakeFlagRequestParams().WithChangeNumber(-1)
		_, err := fetcher.Fetch(fetchOptions)

		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// Verify the URL format
		if receivedURL == "" {
			t.Error("no request was made to the server")
		}

		// Additional check: URL should not contain "s="
		if strings.Contains(receivedURL, "s=") {
			t.Errorf("URL should not contain 's=' parameter, got: %s", receivedURL)
		}

		t.Logf("Received URL: %s", receivedURL)
	})
}

func TestHTTPConfigsFetcherWithRBS(t *testing.T) {
	logger := logging.NewLogger(nil)

	t.Run("fetches and converts configs with RBS", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			response := `{
				"configs": {
					"type": "incremental_update",
					"updated": [
						{
							"identifier": "test-config",
							"changeNumber": 1234567890,
							"default": "off",
							"variants": {
								"on": {"enabled": true},
								"off": {"enabled": false}
							}
						}
					],
					"removed": [],
					"since": 100,
					"till": 1234567890
				},
				"rbs": {
					"type": "incremental_update",
					"updated": [
						{
							"identifier": "test-rbs",
							"trafficTypeName": "user",
							"changeNumber": 1782925341646,
							"targeting": {
								"conditions": [
									{
										"type": "ROLLOUT",
										"combiner": "AND",
										"matchers": [
											{
												"type": "ENDS_WITH",
												"attribute": "email",
												"data": {
													"values": ["split.io"]
												}
											}
										]
									}
								],
								"excluded": {
									"keys": ["user@example.com"],
									"segments": []
								}
							}
						}
					],
					"removed": [],
					"since": 50,
					"till": 1782925341646
				}
			}`

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, response)
		}))
		defer server.Close()

		cfg := conf.AdvancedConfig{
			SdkURL: server.URL,
		}
		metadata := dtos.Metadata{
			SDKVersion: "GoConfigs-1.0.0",
		}
		mockAuth := &mockAuthProvider{}
		fetcher := NewHTTPConfigsFetcher(
			"test-api-key",
			cfg,
			logger,
			metadata,
			mockAuth,
		)

		params := service.MakeFlagRequestParams().WithChangeNumber(100)
		result, err := fetcher.Fetch(params)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// Verify configs
		configs := result.FeatureFlags()
		if len(configs) != 1 {
			t.Fatalf("expected 1 config, got %d", len(configs))
		}

		if configs[0].Name != "test-config" {
			t.Errorf("expected config name 'test-config', got '%s'", configs[0].Name)
		}

		// Verify RBS
		rbsList := result.RuleBasedSegments()
		if len(rbsList) != 1 {
			t.Fatalf("expected 1 RBS, got %d", len(rbsList))
		}

		rbs := rbsList[0]
		if rbs.Name != "test-rbs" {
			t.Errorf("expected RBS name 'test-rbs', got '%s'", rbs.Name)
		}

		if rbs.TrafficTypeName != "user" {
			t.Errorf("expected traffic type 'user', got '%s'", rbs.TrafficTypeName)
		}

		if rbs.Status != "ACTIVE" {
			t.Errorf("expected status 'ACTIVE', got '%s'", rbs.Status)
		}

		// Verify separate since/till tracking
		if result.FFSince() != 100 {
			t.Errorf("expected FFSince 100, got %d", result.FFSince())
		}

		if result.FFTill() != 1234567890 {
			t.Errorf("expected FFTill 1234567890, got %d", result.FFTill())
		}

		if result.RBSince() != 50 {
			t.Errorf("expected RBSince 50, got %d", result.RBSince())
		}

		if result.RBTill() != 1782925341646 {
			t.Errorf("expected RBTill 1782925341646, got %d", result.RBTill())
		}
	})

	t.Run("handles removed RBS", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			response := `{
				"configs": {
					"type": "incremental_update",
					"updated": [],
					"removed": [],
					"since": 0,
					"till": 100
				},
				"rbs": {
					"type": "incremental_update",
					"updated": [
						{
							"identifier": "active-rbs",
							"trafficTypeName": "user",
							"changeNumber": 200,
							"targeting": {
								"conditions": [],
								"excluded": {"keys": [], "segments": []}
							}
						}
					],
					"removed": ["archived-rbs-1", "archived-rbs-2"],
					"since": 50,
					"till": 200
				}
			}`

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, response)
		}))
		defer server.Close()

		cfg := conf.AdvancedConfig{
			SdkURL: server.URL,
		}
		metadata := dtos.Metadata{
			SDKVersion: "GoConfigs-1.0.0",
		}
		mockAuth := &mockAuthProvider{}
		fetcher := NewHTTPConfigsFetcher(
			"test-api-key",
			cfg,
			logger,
			metadata,
			mockAuth,
		)

		params := service.MakeFlagRequestParams().WithChangeNumber(50)
		result, err := fetcher.Fetch(params)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		rbsList := result.RuleBasedSegments()
		// Should have 3 RBS: 1 active + 2 archived
		if len(rbsList) != 3 {
			t.Fatalf("expected 3 RBS (1 active + 2 archived), got %d", len(rbsList))
		}

		activeFound := false
		archivedCount := 0
		archivedNames := make(map[string]bool)

		for _, rbs := range rbsList {
			if rbs.Name == "active-rbs" {
				activeFound = true
				if rbs.Status != "ACTIVE" {
					t.Errorf("expected active-rbs to have status ACTIVE, got %s", rbs.Status)
				}
			} else if rbs.Status == "ARCHIVED" {
				archivedCount++
				archivedNames[rbs.Name] = true
			}
		}

		if !activeFound {
			t.Error("active-rbs not found in RBS list")
		}

		if archivedCount != 2 {
			t.Errorf("expected 2 archived RBS, got %d", archivedCount)
		}

		if !archivedNames["archived-rbs-1"] {
			t.Error("archived-rbs-1 not found in archived RBS")
		}

		if !archivedNames["archived-rbs-2"] {
			t.Error("archived-rbs-2 not found in archived RBS")
		}
	})

	t.Run("continues processing on individual RBS conversion error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			response := `{
				"configs": {
					"type": "incremental_update",
					"updated": [],
					"removed": [],
					"since": 0,
					"till": 100
				},
				"rbs": {
					"type": "incremental_update",
					"updated": [
						{
							"identifier": "valid-rbs",
							"trafficTypeName": "user",
							"changeNumber": 300,
							"targeting": {
								"conditions": [],
								"excluded": {"keys": [], "segments": []}
							}
						},
						{
							"identifier": "",
							"trafficTypeName": "user",
							"changeNumber": 400
						}
					],
					"removed": [],
					"since": 0,
					"till": 400
				}
			}`

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, response)
		}))
		defer server.Close()

		cfg := conf.AdvancedConfig{
			SdkURL: server.URL,
		}
		metadata := dtos.Metadata{
			SDKVersion: "GoConfigs-1.0.0",
		}
		mockAuth := &mockAuthProvider{}
		fetcher := NewHTTPConfigsFetcher(
			"test-api-key",
			cfg,
			logger,
			metadata,
			mockAuth,
		)

		params := service.MakeFlagRequestParams().WithChangeNumber(0)
		result, err := fetcher.Fetch(params)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// Should have successfully converted the valid RBS
		rbsList := result.RuleBasedSegments()
		if len(rbsList) != 1 {
			t.Errorf("expected 1 RBS (skipped invalid one), got %d", len(rbsList))
		}

		if rbsList[0].Name != "valid-rbs" {
			t.Errorf("expected RBS name 'valid-rbs', got '%s'", rbsList[0].Name)
		}
	})

	t.Run("tracks rbTill for incremental fetching", func(t *testing.T) {
		fetchCount := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fetchCount++

			// Verify query parameter order: since before rbSince
			query := r.URL.RawQuery
			sinceIdx := strings.Index(query, "since=")
			rbSinceIdx := strings.Index(query, "rbSince=")
			if sinceIdx == -1 || rbSinceIdx == -1 || sinceIdx >= rbSinceIdx {
				t.Errorf("expected query parameters in order 'since=...&rbSince=...', got '%s'", query)
			}

			rbSince := r.URL.Query().Get("rbSince")

			var response string
			if fetchCount == 1 {
				// First fetch: rbSince should be -1
				if rbSince != "-1" {
					t.Errorf("first fetch: expected rbSince=-1, got %s", rbSince)
				}
				response = `{
					"configs": {
						"type": "incremental_update",
						"updated": [],
						"removed": [],
						"since": -1,
						"till": 100
					},
					"rbs": {
						"type": "incremental_update",
						"updated": [{"identifier": "rbs-1", "trafficTypeName": "user", "changeNumber": 50}],
						"removed": [],
						"since": -1,
						"till": 1234567890
					}
				}`
			} else {
				// Second fetch: rbSince should be previous rbTill (1234567890)
				if rbSince != "1234567890" {
					t.Errorf("second fetch: expected rbSince=1234567890, got %s", rbSince)
				}
				response = `{
					"configs": {
						"type": "incremental_update",
						"updated": [],
						"removed": [],
						"since": 100,
						"till": 200
					},
					"rbs": {
						"type": "incremental_update",
						"updated": [{"identifier": "rbs-2", "trafficTypeName": "user", "changeNumber": 150}],
						"removed": [],
						"since": 1234567890,
						"till": 9876543210
					}
				}`
			}

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, response)
		}))
		defer server.Close()

		cfg := conf.AdvancedConfig{
			SdkURL: server.URL,
		}
		metadata := dtos.Metadata{
			SDKVersion: "GoConfigs-1.0.0",
		}
		mockAuth := &mockAuthProvider{}
		fetcher := NewHTTPConfigsFetcher(
			"test-api-key",
			cfg,
			logger,
			metadata,
			mockAuth,
		)

		// First fetch
		params := service.MakeFlagRequestParams().WithChangeNumber(-1)
		result1, err := fetcher.Fetch(params)
		if err != nil {
			t.Fatalf("first fetch failed: %v", err)
		}

		if result1.RBTill() != 1234567890 {
			t.Errorf("first fetch: expected RBTill=1234567890, got %d", result1.RBTill())
		}

		// Second fetch - should use rbSince=1234567890
		params = service.MakeFlagRequestParams().WithChangeNumber(100)
		result2, err := fetcher.Fetch(params)
		if err != nil {
			t.Fatalf("second fetch failed: %v", err)
		}

		if result2.RBTill() != 9876543210 {
			t.Errorf("second fetch: expected RBTill=9876543210, got %d", result2.RBTill())
		}

		if fetchCount != 2 {
			t.Errorf("expected 2 fetches, got %d", fetchCount)
		}
	})

	t.Run("preserves lastRBTill when rbs field is absent from response", func(t *testing.T) {
		// Regression test: when a poll response omits the rbs field entirely, the Go
		// zero-value (0) was overwriting lastRBTill, causing the next fetch to send
		// rbSince=-1 (first-fetch sentinel) instead of the previously seen rbTill.
		fetchCount := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fetchCount++
			rbSince := r.URL.Query().Get("rbSince")

			var response string
			switch fetchCount {
			case 1:
				// First fetch: rbs present, rbSince=-1
				if rbSince != "-1" {
					t.Errorf("fetch 1: expected rbSince=-1, got %s", rbSince)
				}
				response = `{
					"configs": {"updated": [], "removed": [], "since": -1, "till": 100},
					"rbs": {"updated": [], "removed": [], "since": -1, "till": 2000}
				}`
			case 2:
				// Second fetch: rbs absent from response, rbSince should be 2000
				if rbSince != "2000" {
					t.Errorf("fetch 2: expected rbSince=2000, got %s", rbSince)
				}
				// Response omits the rbs field entirely
				response = `{
					"configs": {"updated": [], "removed": [], "since": 100, "till": 200}
				}`
			case 3:
				// Third fetch: rbSince must still be 2000, not reset to -1
				if rbSince != "2000" {
					t.Errorf("fetch 3: expected rbSince=2000 (preserved), got %s", rbSince)
				}
				response = `{
					"configs": {"updated": [], "removed": [], "since": 200, "till": 300}
				}`
			}

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, response)
		}))
		defer server.Close()

		cfg := conf.AdvancedConfig{SdkURL: server.URL}
		mockAuth := &mockAuthProvider{}
		fetcher := NewHTTPConfigsFetcher("test-api-key", cfg, logging.NewLogger(nil), dtos.Metadata{SDKVersion: "GoConfigs-1.0.0"}, mockAuth)

		for i, since := range []int64{-1, 100, 200} {
			_, err := fetcher.Fetch(service.MakeFlagRequestParams().WithChangeNumber(since))
			if err != nil {
				t.Fatalf("fetch %d failed: %v", i+1, err)
			}
		}

		if fetchCount != 3 {
			t.Errorf("expected 3 fetches, got %d", fetchCount)
		}
	})
}

func TestHTTPConfigsFetcherTypeClassification(t *testing.T) {
	logger := logging.NewLogger(nil)

	t.Run("carries type/subtype onto every stored definition", func(t *testing.T) {
		// A mix of standard, AI (llm_call), AI with an implicit subtype, and AI with an unsupported
		// subtype. Per the spec appendix, none are dropped at storage time; all are stored and each
		// carries its type/subtype on the resulting SplitDTO.
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			response := `{
				"configs": {
					"updated": [
						{"identifier": "standard-config", "changeNumber": 1, "default": "off", "variants": {"off": {}}},
						{"identifier": "ai-config", "type": "ai", "subtype": "llm_call", "changeNumber": 1, "default": "off", "variants": {"off": {}}},
						{"identifier": "ai-implicit", "type": "ai", "changeNumber": 1, "default": "off", "variants": {"off": {}}},
						{"identifier": "ai-unsupported", "type": "ai", "subtype": "future_kind", "changeNumber": 1, "default": "off", "variants": {"off": {}}}
					],
					"since": 0,
					"till": 100
				}
			}`
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, response)
		}))
		defer server.Close()

		cfg := conf.AdvancedConfig{SdkURL: server.URL}
		mockAuth := &mockAuthProvider{}
		fetcher := NewHTTPConfigsFetcher("test-api-key", cfg, logger, dtos.Metadata{SDKVersion: "GoConfigs-1.0.0"}, mockAuth)

		result, err := fetcher.Fetch(service.MakeFlagRequestParams().WithChangeNumber(0))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// Nothing dropped: all four configs are in the single definitions list.
		if got := len(result.FeatureFlags()); got != 4 {
			t.Fatalf("expected 4 stored configs (none dropped), got %d", got)
		}

		byName := make(map[string]dtos.SplitDTO)
		for _, def := range result.FeatureFlags() {
			byName[def.Name] = def
		}

		cases := []struct {
			name    string
			typ     string
			subtype string
		}{
			// standard configs default type to "standard" with no subtype
			{"standard-config", string(localDtos.ConfigTypeStandard), ""},
			{"ai-config", string(localDtos.ConfigTypeAI), string(localDtos.ConfigSubtypeLLMCall)},
			{"ai-implicit", string(localDtos.ConfigTypeAI), string(localDtos.ConfigSubtypeLLMCall)}, // subtype defaults to llm_call
			{"ai-unsupported", string(localDtos.ConfigTypeAI), "future_kind"},
		}
		for _, c := range cases {
			def, ok := byName[c.name]
			if !ok {
				t.Errorf("%s: expected the config to be stored", c.name)
				continue
			}
			if def.Type != c.typ {
				t.Errorf("%s: expected type %q, got %q", c.name, c.typ, def.Type)
			}
			if def.Subtype != c.subtype {
				t.Errorf("%s: expected subtype %q, got %q", c.name, c.subtype, def.Subtype)
			}
		}
	})

	t.Run("removed configs come back as ARCHIVED placeholders", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			response := `{
				"configs": {"updated": [], "removed": ["gone"], "since": 100, "till": 200}
			}`
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, response)
		}))
		defer server.Close()

		cfg := conf.AdvancedConfig{SdkURL: server.URL}
		mockAuth := &mockAuthProvider{}
		fetcher := NewHTTPConfigsFetcher("test-api-key", cfg, logger, dtos.Metadata{SDKVersion: "GoConfigs-1.0.0"}, mockAuth)

		result, err := fetcher.Fetch(service.MakeFlagRequestParams().WithChangeNumber(100))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		defs := result.FeatureFlags()
		if len(defs) != 1 {
			t.Fatalf("expected 1 ARCHIVED placeholder, got %d", len(defs))
		}
		if defs[0].Name != "gone" || defs[0].Status != "ARCHIVED" {
			t.Errorf("expected ARCHIVED placeholder for 'gone', got name=%q status=%q", defs[0].Name, defs[0].Status)
		}
	})
}

func TestNormalizeTill(t *testing.T) {
	tests := []struct {
		name     string
		input    int64
		expected int64
	}{
		{
			name:     "till=0 is normalized to -1",
			input:    0,
			expected: -1,
		},
		{
			name:     "positive till values are preserved",
			input:    1234567890,
			expected: 1234567890,
		},
		{
			name:     "negative till values are preserved",
			input:    -1,
			expected: -1,
		},
		{
			name:     "large till values are preserved",
			input:    9999999999,
			expected: 9999999999,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := normalizeTill(tt.input)
			if result != tt.expected {
				t.Errorf("normalizeTill(%d) = %d, want %d", tt.input, result, tt.expected)
			}
		})
	}
}
