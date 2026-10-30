package e2e

import (
	"testing"
	"time"

	"github.com/splitio/go-configs-client/client"
	"github.com/splitio/go-configs-client/settings"
)

// TestStreamingWiring exercises the full client against the same mock backend with streaming
// enabled and disabled. The mock auth endpoint doesn't grant push access, so the
// SyncMode=streaming run must fall back to polling (commons' pushStatusWatcher) and still
// reach the same ready state and evaluation results as the SyncMode=polling run.
func TestStreamingWiring(t *testing.T) {
	server := setupMockServer(t, "testdata/evaluations.configs.json")
	defer server.Close()

	tc := CSVTestCase{
		ConfigName:      "int_matcher",
		MatchingKey:     "any-key",
		ExpectedVariant: "control",
	}
	testCases, err := readCSVTestCases("testdata/evaluations.expected-configs.csv")
	if err != nil {
		t.Fatalf("Failed to read test cases: %v", err)
	}
	if len(testCases) > 0 {
		tc = testCases[0]
	}

	run := func(t *testing.T, streamingEnabled bool) client.Config {
		cfg := settings.Default()
		cfg.Advanced.ConfigsURL = server.URL
		cfg.Advanced.AuthServiceURL = server.URL
		cfg.Advanced.EventsURL = server.URL
		cfg.Advanced.QueueSize = 250000
		if streamingEnabled {
			cfg.Advanced.SyncMode = settings.SyncModeStreaming
		} else {
			cfg.Advanced.SyncMode = settings.SyncModePolling
		}
		cfg.BlockUntilReady = 15
		cfg.LoggerConfig.LogLevel = 2

		cli, err := client.NewClient("test-api-key", cfg)
		if err != nil {
			t.Fatalf("Failed to create client (streamingEnabled=%v): %v", streamingEnabled, err)
		}

		if err := cli.BlockUntilReady(); err != nil {
			cli.Destroy()
			t.Fatalf("Client failed to become ready (streamingEnabled=%v): %v", streamingEnabled, err)
		}

		result := evaluateConfig(cli, tc)

		// Destroy() must return promptly: it stops the sync manager (which, in turn, stops the
		// push manager and its config worker when streaming was enabled) and the auth provider.
		done := make(chan struct{})
		go func() {
			cli.Destroy()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("Destroy() did not return within 5s (streamingEnabled=%v)", streamingEnabled)
		}

		return result
	}

	var streamingResult, pollingResult client.Config
	t.Run("streaming_enabled", func(t *testing.T) { streamingResult = run(t, true) })
	t.Run("streaming_disabled", func(t *testing.T) { pollingResult = run(t, false) })

	if !compareConfigs(streamingResult, pollingResult.Variant(), jsonString(pollingResult.Value())) {
		t.Errorf("expected identical evaluation results regardless of streaming mode: streaming=%s/%v polling=%s/%v",
			streamingResult.Variant(), streamingResult.Value(), pollingResult.Variant(), pollingResult.Value())
	}
}
