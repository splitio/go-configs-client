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

// TestSegmentWithData tests segment fetching with actual segment matchers
func TestSegmentWithData(t *testing.T) {
	segmentFetchCount := 0

	// Create mock server
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Logf("Request: %s %s", r.Method, r.URL.Path)

		switch {
		case strings.Contains(r.URL.Path, "/auth"):
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			token := "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjk5OTk5OTk5OTksImlhdCI6MTczNDU2NDI5MH0.mock-signature"
			fmt.Fprintf(w, `{"token":"%s","config":{"streaming":{"enabled":true,"delay":60}}}`, token)

		case strings.Contains(r.URL.Path, "/configs"):
			// Return config WITH segment matcher
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			configsJSON := `{
				"configs": {
					"type": "CONFIG",
					"since": -1,
					"till": 1000,
					"updated": [{
						"identifier": "test_config",
						"targeting": {
							"default": "control",
							"seed": 12345,
							"trafficAllocation": 100,
							"trafficAllocationSeed": 12345,
							"conditions": [{
								"type": "WHITELIST",
								"combiner": "AND",
								"partitions": [{"variant": "on", "size": 100}],
								"matchers": [{
									"type": "IN_SEGMENT",
									"attribute": null,
									"negate": false,
									"data": {"segment": "test_segment"}
								}]
							}]
						},
						"variants": {
							"on": {"enabled": true},
							"control": {"enabled": false}
						},
						"default": "control",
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
			segmentFetchCount++
			t.Logf("Segment fetch #%d: %s", segmentFetchCount, r.URL.Path)
			// Return segment data
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			since := r.URL.Query().Get("since")
			segment := `{"name":"test_segment","since":` + since + `,"till":1000,"added":["user-123"],"removed":[]}`
			w.Write([]byte(segment))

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
	cfg.BlockUntilReady = 5 // 5 second timeout
	cfg.LoggerConfig.LogLevel = 2 // WARNING level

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
	t.Logf("Client is ready - segment fetched %d times", segmentFetchCount)

	// Evaluate config for user in segment
	result := cli.GetConfig("test_config", &client.Target{
		Key: client.Key{MatchingKey: "user-123"},
	}, nil)

	if result.Variant() != "on" {
		t.Errorf("Expected variant=on for user-123 (in segment), got %s", result.Variant())
	}

	// Evaluate config for user NOT in segment
	result2 := cli.GetConfig("test_config", &client.Target{
		Key: client.Key{MatchingKey: "user-999"},
	}, nil)

	if result2.Variant() != "control" {
		t.Errorf("Expected variant=control for user-999 (not in segment), got %s", result2.Variant())
	}
}
