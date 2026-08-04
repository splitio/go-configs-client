package e2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/splitio/go-configs-client/v1/client"
	"github.com/splitio/go-configs-client/v1/settings"
)

// TestSegmentFetchSimple tests segment fetching in isolation
func TestSegmentFetchSimple(t *testing.T) {
	// Create a simple mock server
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Logf("Request: %s %s", r.Method, r.URL.Path)

		switch {
		case strings.Contains(r.URL.Path, "/auth"):
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			token := "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjk5OTk5OTk5OTksImlhdCI6MTczNDU2NDI5MH0.mock-signature"
			fmt.Fprintf(w, `{"token":"%s","config":{"streaming":{"enabled":true,"delay":60}}}`, token)

		case strings.Contains(r.URL.Path, "/configs"):
			// Return a simple config WITHOUT segment matchers
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			configsJSON := `{
				"configs": {
					"type": "CONFIG",
					"since": -1,
					"till": 1000,
					"updated": [{
						"identifier": "simple_config",
						"default": "control",
						"variants": {
							"control": {"value": "default"}
						},
						"changeNumber": 1000
					}],
					"removed": []
				},
				"rbs": {
					"type": "RULE_BASED_SEGMENT",
					"since": -1,
					"till": 1000,
					"updated": [],
					"removed": []
				}
			}`
			w.Write([]byte(configsJSON))

		case strings.Contains(r.URL.Path, "/segmentChanges"):
			// This should NOT be called since config has no segment matchers
			t.Errorf("Unexpected segment request: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotImplemented)

		case strings.Contains(r.URL.Path, "/events/bulk"):
			w.WriteHeader(http.StatusOK)

		case strings.Contains(r.URL.Path, "/testImpressions/bulk"):
			w.WriteHeader(http.StatusOK)

		case strings.Contains(r.URL.Path, "/metrics"):
			w.WriteHeader(http.StatusOK)

		default:
			t.Logf("Unhandled request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer server.Close()

	// Create client
	cfg := settings.Default()
	cfg.Advanced.ConfigsURL = server.URL
	cfg.Advanced.AuthServiceURL = server.URL
	cfg.Advanced.EventsURL = server.URL
	cfg.BlockUntilReady = 3 // Short timeout
	cfg.LoggerConfig.LogLevel = 4 // DEBUG level

	cli, err := client.NewClient("test-api-key", cfg)
	if err != nil {
		t.Fatalf("Failed to create client: %v", err)
	}
	defer cli.Destroy()

	// Wait for client to be ready
	err = cli.BlockUntilReady()
	if err != nil {
		t.Fatalf("Client failed to become ready: %v", err)
	}
	t.Logf("Client is ready")

	// Evaluate config
	result := cli.GetConfig("simple_config", &client.Target{
		Key: client.Key{MatchingKey: "user-123"},
	}, nil)

	if result.Variant() != "control" {
		t.Errorf("Expected variant=control, got %s", result.Variant())
	}
}
