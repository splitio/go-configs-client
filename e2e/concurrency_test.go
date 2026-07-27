package e2e

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/splitio/go-configs-client/v1/client"
	"github.com/splitio/go-configs-client/v1/settings"
)

// TestConcurrentEvaluations verifies thread-safety of GetConfig under concurrent load
func TestConcurrentEvaluations(t *testing.T) {
	// Setup mock server with a simple config
	server := setupMockServer(t, "testdata/evaluations.configs.json")
	defer server.Close()

	// Create client
	cfg := settings.Default()
	cfg.Advanced.ConfigsURL = server.URL
	cfg.Advanced.AuthServiceURL = server.URL
	cfg.Advanced.EventsURL = server.URL
	cfg.Advanced.QueueSize = 500000 // Large queue for high concurrency
	cfg.BlockUntilReady = 15       // Increased timeout for segment synchronization
	cfg.LoggerConfig.LogLevel = 3  // ERROR level to reduce noise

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

	// Test 1: Concurrent GetConfig calls
	t.Run("ConcurrentGetConfig", func(t *testing.T) {
		const (
			numGoroutines = 100
			callsPerRoutine = 100
		)

		var wg sync.WaitGroup
		var successCount atomic.Int64
		var failureCount atomic.Int64

		// Start goroutines
		for i := 0; i < numGoroutines; i++ {
			wg.Add(1)
			go func(routineID int) {
				defer wg.Done()

				for j := 0; j < callsPerRoutine; j++ {
					// Evaluate different configs
					configName := "config_all_keys"
					key := fmt.Sprintf("user_%d_%d", routineID, j)

					target := &client.Target{
						Key: client.Key{
							MatchingKey: key,
						},
					}

					result := cli.GetConfig(configName, target, nil)

					// Verify result is valid
					if result.Variant() != "" {
						successCount.Add(1)
					} else {
						failureCount.Add(1)
					}
				}
			}(i)
		}

		// Wait for all goroutines to complete
		wg.Wait()

		totalCalls := int64(numGoroutines * callsPerRoutine)
		succeeded := successCount.Load()
		failed := failureCount.Load()

		t.Logf("Concurrent evaluations: %d total, %d succeeded, %d failed",
			totalCalls, succeeded, failed)

		// All calls should succeed
		if succeeded != totalCalls {
			t.Errorf("Expected %d successful calls, got %d", totalCalls, succeeded)
		}

		if failed > 0 {
			t.Errorf("Expected 0 failed calls, got %d", failed)
		}
	})

	// Test 2: Concurrent Track calls
	t.Run("ConcurrentTrack", func(t *testing.T) {
		const (
			numGoroutines = 50
			tracksPerRoutine = 50
		)

		var wg sync.WaitGroup
		var successCount atomic.Int64

		for i := 0; i < numGoroutines; i++ {
			wg.Add(1)
			go func(routineID int) {
				defer wg.Done()

				for j := 0; j < tracksPerRoutine; j++ {
					key := fmt.Sprintf("user_%d_%d", routineID, j)
					value := float64(j)

					success := cli.Track(key, "user", "test_event", &value, nil)
					if success {
						successCount.Add(1)
					}
				}
			}(i)
		}

		wg.Wait()

		totalTracks := int64(numGoroutines * tracksPerRoutine)
		succeeded := successCount.Load()

		t.Logf("Concurrent tracks: %d total, %d succeeded", totalTracks, succeeded)

		// Most tracks should succeed (some might be dropped if queue is full)
		if succeeded < totalTracks*9/10 { // At least 90%
			t.Errorf("Expected at least 90%% successful tracks, got %d/%d", succeeded, totalTracks)
		}
	})

	// Test 3: Mixed concurrent operations
	t.Run("MixedConcurrentOperations", func(t *testing.T) {
		const (
			numGoroutines = 50
			opsPerRoutine = 50
		)

		var wg sync.WaitGroup

		for i := 0; i < numGoroutines; i++ {
			wg.Add(1)
			go func(routineID int) {
				defer wg.Done()

				for j := 0; j < opsPerRoutine; j++ {
					key := fmt.Sprintf("user_%d_%d", routineID, j)

					// Alternate between GetConfig and Track
					if j%2 == 0 {
						target := &client.Target{
							Key: client.Key{
								MatchingKey: key,
							},
						}
						cli.GetConfig("config_all_keys", target, nil)
					} else {
						value := float64(j)
						cli.Track(key, "user", "mixed_event", &value, nil)
					}
				}
			}(i)
		}

		wg.Wait()
		t.Log("Mixed operations completed successfully")
	})
}

// TestConcurrentClientLifecycle tests concurrent access during client lifecycle changes
func TestConcurrentClientLifecycle(t *testing.T) {
	server := setupMockServer(t, "testdata/evaluations.configs.json")
	defer server.Close()

	t.Run("GetConfigDuringInitialization", func(t *testing.T) {
		cfg := settings.Default()
		cfg.Advanced.ConfigsURL = server.URL
		cfg.Advanced.AuthServiceURL = server.URL
		cfg.Advanced.EventsURL = server.URL
		cfg.BlockUntilReady = 5
		cfg.LoggerConfig.LogLevel = 3

		cli, err := client.NewClient("test-api-key", cfg)
		if err != nil {
			t.Fatalf("Failed to create client: %v", err)
		}
		defer cli.Destroy()

		// Start evaluations immediately (before ready)
		var wg sync.WaitGroup
		for i := 0; i < 10; i++ {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()

				target := &client.Target{
					Key: client.Key{
						MatchingKey: fmt.Sprintf("user_%d", id),
					},
				}

				// This should not panic, might return default treatment
				result := cli.GetConfig("config_all_keys", target, nil)
				if result.Variant() == "" {
					t.Logf("Got empty variant during initialization (expected)")
				}
			}(i)
		}

		// Wait for client to be ready
		cli.BlockUntilReady()

		wg.Wait()
	})

	t.Run("IsReadyDuringOperations", func(t *testing.T) {
		cfg := settings.Default()
		cfg.Advanced.ConfigsURL = server.URL
		cfg.Advanced.AuthServiceURL = server.URL
		cfg.Advanced.EventsURL = server.URL
		cfg.BlockUntilReady = 5
		cfg.LoggerConfig.LogLevel = 3

		cli, err := client.NewClient("test-api-key", cfg)
		if err != nil {
			t.Fatalf("Failed to create client: %v", err)
		}
		defer cli.Destroy()

		cli.BlockUntilReady()

		// Continuously check IsReady while doing operations
		done := make(chan bool)
		var wg sync.WaitGroup

		// Goroutine checking IsReady
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-done:
					return
				default:
					if !cli.IsReady() {
						t.Error("Client became not ready during operations")
					}
					time.Sleep(10 * time.Millisecond)
				}
			}
		}()

		// Goroutines doing evaluations
		for i := 0; i < 10; i++ {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for j := 0; j < 100; j++ {
					target := &client.Target{
						Key: client.Key{
							MatchingKey: fmt.Sprintf("user_%d_%d", id, j),
						},
					}
					cli.GetConfig("config_all_keys", target, nil)
				}
			}(i)
		}

		// Wait for operations
		time.Sleep(1 * time.Second)
		close(done)
		wg.Wait()
	})
}

// TestRaceConditions runs specific scenarios that could expose race conditions
func TestRaceConditions(t *testing.T) {
	// Note: Run with -race flag to detect race conditions
	server := setupMockServer(t, "testdata/evaluations.configs.json")
	defer server.Close()

	cfg := settings.Default()
	cfg.Advanced.ConfigsURL = server.URL
	cfg.Advanced.AuthServiceURL = server.URL
	cfg.Advanced.EventsURL = server.URL
	cfg.BlockUntilReady = 5
	cfg.LoggerConfig.LogLevel = 3

	cli, err := client.NewClient("test-api-key", cfg)
	if err != nil {
		t.Fatalf("Failed to create client: %v", err)
	}
	defer cli.Destroy()

	cli.BlockUntilReady()

	t.Run("SameKeyDifferentGoroutines", func(t *testing.T) {
		// Multiple goroutines evaluating the same key
		const numGoroutines = 50
		var wg sync.WaitGroup

		for i := 0; i < numGoroutines; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				target := &client.Target{
					Key: client.Key{
						MatchingKey: "shared_key",
					},
					Attributes: map[string]interface{}{
						"age": 25,
					},
				}
				cli.GetConfig("config_all_keys", target, nil)
			}()
		}

		wg.Wait()
	})

	t.Run("ReadWriteAttributes", func(t *testing.T) {
		// Test concurrent reads with shared attribute map
		sharedAttrs := map[string]interface{}{
			"plan": "premium",
			"age":  30,
		}

		var wg sync.WaitGroup
		for i := 0; i < 20; i++ {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()

				// Create new map to avoid sharing (defensive copy)
				attrs := make(map[string]interface{})
				for k, v := range sharedAttrs {
					attrs[k] = v
				}
				attrs["user_id"] = id

				target := &client.Target{
					Key: client.Key{
						MatchingKey: fmt.Sprintf("user_%d", id),
					},
					Attributes: attrs,
				}
				cli.GetConfig("config_all_keys", target, nil)
			}(i)
		}

		wg.Wait()
	})
}
