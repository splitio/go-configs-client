package e2e

import (
	"testing"
	"time"

	"github.com/splitio/go-configs-client/client"
	"github.com/splitio/go-configs-client/settings"
)

// singleSyncWaitBeyondPollingRate is how long the tests wait to prove nothing syncs again. It is
// longer than the polling rate they configure (the 5s minimum), so a polling loop that wrongly
// started would have fired by then.
const (
	singleSyncPollingRate           = 5
	singleSyncWaitBeyondPollingRate = 7 * time.Second
)

// newSyncModeClient builds a client against backend (configs/auth/events) and stream (SSE) in the
// given sync mode, with the minimum polling rate so any polling would show up quickly. It waits
// for readiness unless waitReady is false.
func newSyncModeClient(t *testing.T, backend *mockBackend, stream *sseStream, mode string, waitReady bool) *client.ConfigsClient {
	t.Helper()
	cfg := settings.Default()
	cfg.Advanced.ConfigsURL = backend.Server.URL
	cfg.Advanced.AuthServiceURL = backend.Server.URL
	cfg.Advanced.EventsURL = backend.Server.URL
	cfg.Advanced.StreamingURL = stream.Server.URL
	cfg.Advanced.QueueSize = 250000
	cfg.Advanced.SyncMode = mode
	cfg.TaskPeriods.PollingRate = singleSyncPollingRate
	cfg.BlockUntilReady = 15
	cfg.LoggerConfig.LogLevel = 2

	cli, err := client.NewClient("test-api-key", cfg)
	if err != nil {
		t.Fatalf("failed to create client (SyncMode=%q): %v", mode, err)
	}
	if waitReady {
		if err := cli.BlockUntilReady(); err != nil {
			cli.Destroy()
			t.Fatalf("client failed to become ready (SyncMode=%q): %v", mode, err)
		}
	}
	return cli
}

// destroyWithin fails the test if Destroy() doesn't return promptly.
func destroyWithin(t *testing.T, cli *client.ConfigsClient, timeout time.Duration) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		cli.Destroy()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
		t.Fatalf("Destroy() did not return within %s", timeout)
	}
}

// evaluateWhitelist evaluates the "whitelist" config of evaluations.configs.json for a key it
// serves "allowed" to, so a real (non-control) result proves the fetched config is in use.
func evaluateWhitelist(cli *client.ConfigsClient) client.Config {
	return cli.GetConfig("whitelist", &client.Target{Key: client.Key{MatchingKey: "facundo@split.io"}}, nil)
}

const whitelistExpectedVariant = "allowed"

// TestSingleSync covers the singleSync sync mode end to end: one sync at init, no streaming, no
// polling, reporting still works, and a failed first fetch is retried.
//
// "One fetch" means one sync at init: commons' initial sync can take more than one request
// (it pages /configs until it reaches the till), so the tests compare request counts taken right
// after the client is ready with counts taken after waiting past the polling rate.
func TestSingleSync(t *testing.T) {
	t.Run("fetches_once_and_never_syncs_again", func(t *testing.T) {
		t.Parallel()
		backend := newMockBackend(t, "testdata/evaluations.configs.json")
		defer backend.Server.Close()
		// Grant push so that, if single sync wrongly enabled streaming, it would connect.
		backend.EnablePush(pushEnabledAuthToken())
		stream := newSSEStream(t)
		defer stream.Server.Close()

		cli := newSyncModeClient(t, backend, stream, settings.SyncModeSingleSync, true)
		defer cli.Destroy()

		configsAfterReady := backend.RequestCount("configs")
		segmentsAfterReady := backend.RequestCount("segments")
		if configsAfterReady == 0 {
			t.Fatal("expected the initial sync to fetch configs")
		}

		if got := evaluateWhitelist(cli); got.Variant() != whitelistExpectedVariant {
			t.Errorf("expected the fetched config to be served (%q), got %q", whitelistExpectedVariant, got.Variant())
		}

		// Absence can't be awaited, so wait past the polling rate and check nothing happened.
		time.Sleep(singleSyncWaitBeyondPollingRate)

		if got := backend.RequestCount("configs"); got != configsAfterReady {
			t.Errorf("configs requests = %d after waiting, want %d (no fetch after init)", got, configsAfterReady)
		}
		if got := backend.RequestCount("segments"); got != segmentsAfterReady {
			t.Errorf("segment requests = %d after waiting, want %d (no fetch after init)", got, segmentsAfterReady)
		}
		if got := stream.ConnectionCount(); got != 0 {
			t.Errorf("SSE connections = %d, want 0 in single sync mode", got)
		}
	})

	t.Run("still_reports_impressions_and_events", func(t *testing.T) {
		t.Parallel()
		backend := newMockBackend(t, "testdata/evaluations.configs.json")
		defer backend.Server.Close()
		stream := newSSEStream(t)
		defer stream.Server.Close()

		cli := newSyncModeClient(t, backend, stream, settings.SyncModeSingleSync, true)

		evaluateWhitelist(cli)
		value := 1.0
		if !cli.Track("user123", "user", "single_sync_event", &value, nil) {
			t.Error("expected Track to accept the event")
		}

		// Destroy flushes queued impressions and events, so no wait for the push period is needed.
		destroyWithin(t, cli, 10*time.Second)

		if got := backend.RequestCount("impressions"); got == 0 {
			t.Error("expected impressions to be reported in single sync mode")
		}
		if got := backend.RequestCount("events"); got == 0 {
			t.Error("expected track events to be reported in single sync mode")
		}
	})

	t.Run("failed_first_fetch_is_retried", func(t *testing.T) {
		t.Parallel()
		backend := newMockBackend(t, "testdata/evaluations.configs.json")
		defer backend.Server.Close()
		stream := newSSEStream(t)
		defer stream.Server.Close()
		backend.FailNextConfigsRequests(1)

		cli := newSyncModeClient(t, backend, stream, settings.SyncModeSingleSync, false)
		defer cli.Destroy()

		// Until a retry succeeds, evaluations return the default (control).
		if got := evaluateWhitelist(cli); got.Variant() != "control" {
			t.Errorf("expected control before the retry succeeds, got %q", got.Variant())
		}

		// The retry (existing backoff, RetryEnabled=true) succeeds and the client becomes ready.
		if err := cli.BlockUntilReady(); err != nil {
			t.Fatalf("client did not become ready after the retry: %v", err)
		}
		if got := evaluateWhitelist(cli); got.Variant() != whitelistExpectedVariant {
			t.Errorf("expected the fetched config (%q) after the retry succeeded, got %q", whitelistExpectedVariant, got.Variant())
		}

		configsAfterReady := backend.RequestCount("configs")
		if configsAfterReady < 2 {
			t.Errorf("configs requests = %d, want at least 2 (the failed attempt and the retry)", configsAfterReady)
		}

		time.Sleep(singleSyncWaitBeyondPollingRate)
		if got := backend.RequestCount("configs"); got != configsAfterReady {
			t.Errorf("configs requests = %d after waiting, want %d (no fetch after the retry succeeded)", got, configsAfterReady)
		}
	})
}

// TestSyncModeRegression checks that the other modes still behave as before, and that the checks
// in TestSingleSync can actually detect a stream or a polling loop.
func TestSyncModeRegression(t *testing.T) {
	t.Run("polling_keeps_polling", func(t *testing.T) {
		t.Parallel()
		backend := newMockBackend(t, "testdata/evaluations.configs.json")
		defer backend.Server.Close()
		stream := newSSEStream(t)
		defer stream.Server.Close()

		cli := newSyncModeClient(t, backend, stream, settings.SyncModePolling, true)
		defer cli.Destroy()

		configsAfterReady := backend.RequestCount("configs")
		assertEventually(t, 10*time.Second, func() bool {
			return backend.RequestCount("configs") > configsAfterReady
		}, "expected polling mode to keep fetching configs")
		if got := stream.ConnectionCount(); got != 0 {
			t.Errorf("SSE connections = %d, want 0 in polling mode", got)
		}
	})

	// streaming, an empty value and an unknown value (which falls back to the default with a
	// warning) all connect to the stream.
	for name, mode := range map[string]string{
		"streaming_connects":             settings.SyncModeStreaming,
		"empty_mode_acts_as_streaming":   "",
		"unknown_mode_acts_as_streaming": "singlesync",
	} {
		mode := mode
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			backend := newMockBackend(t, "testdata/evaluations.configs.json")
			defer backend.Server.Close()
			backend.EnablePush(pushEnabledAuthToken())
			stream := newSSEStream(t)
			defer stream.Server.Close()

			cli := newSyncModeClient(t, backend, stream, mode, true)
			defer cli.Destroy()

			stream.WaitForConnect(t, 5*time.Second)
		})
	}
}
