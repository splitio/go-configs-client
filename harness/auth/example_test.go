package auth_test

import (
	"fmt"
	"log"
	"net/http"

	"github.com/splitio/go-configs-client/harness/auth"
	"github.com/splitio/go-toolkit/v5/logging"
)

// ExampleNewAuthProvider demonstrates basic usage of the auth package
func ExampleNewAuthProvider() {
	// Setup logger
	logger := logging.NewLogger(nil)

	// Create storage
	storage := auth.NewInMemoryCredentialStorage()

	// Create listener for logging
	listener := auth.NewLoggingAuthListener(logger)

	// Create HTTP fetcher
	fetcher := auth.NewHTTPCredentialFetcher(auth.HTTPCredentialFetcherConfig{
		APIKey:  "your-api-key",
		BaseURL: "https://sdk.split.io",
		Logger:  logger,
	})

	// Create auth provider
	provider := auth.NewAuthProvider(fetcher, storage, listener)

	// Get credential
	credential, err := provider.Credential()
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println("Token received")
	fmt.Println("Push enabled:", credential.PushEnabled)
	// Output is non-deterministic due to network call
}

// ExampleNewHTTPCredentialFetcher shows how to use JWT with HTTP requests
func ExampleNewHTTPCredentialFetcher() {
	logger := logging.NewLogger(nil)
	storage := auth.NewInMemoryCredentialStorage()
	listener := auth.NewLoggingAuthListener(logger)

	fetcher := auth.NewHTTPCredentialFetcher(auth.HTTPCredentialFetcherConfig{
		APIKey:  "your-api-key",
		BaseURL: "https://sdk.split.io",
		Logger:  logger,
	})

	provider := auth.NewAuthProvider(fetcher, storage, listener)

	// Function to make authenticated request
	makeRequest := func() (*http.Response, error) {
		// Get credential
		credential, err := provider.Credential()
		if err != nil {
			return nil, err
		}

		// Create request
		req, err := http.NewRequest("GET", "https://sdk.split.io/api/v2/configs", nil)
		if err != nil {
			return nil, err
		}

		// Add JWT token
		req.Header.Set("Authorization", "Bearer "+credential.Token)

		// Make request
		client := &http.Client{}
		return client.Do(req)
	}

	// Make request
	resp, err := makeRequest()
	if err != nil {
		log.Fatal(err)
	}
	defer resp.Body.Close()

	// Handle 401 - retry with new token
	if resp.StatusCode == 401 {
		// Invalidate cached token
		provider.Invalidate()

		// Retry once with fresh token
		resp, err = makeRequest()
		if err != nil {
			log.Fatal(err)
		}
		defer resp.Body.Close()
	}

	fmt.Println("Request completed with status:", resp.StatusCode)
}

// ExampleAuthListener shows how to implement a custom listener
func ExampleAuthListener() {
	// Custom listener that tracks metrics
	type MetricsListener struct {
		fetchCount   int
		cacheHits    int
		fetchErrors  int
	}

	listener := &MetricsListener{}

	// Implement AuthListener interface
	var _ auth.AuthListener = (*struct {
		*MetricsListener
		auth.NoOpAuthListener
	})(nil)

	// Override specific callbacks
	onFetchStarted := func() {
		listener.fetchCount++
	}
	onReturnedFromStorage := func(*auth.JwtCredential) {
		listener.cacheHits++
	}
	onFetchFailed := func(error) {
		listener.fetchErrors++
	}

	_, _ = onFetchStarted, onReturnedFromStorage
	_ = onFetchFailed

	fmt.Println("Custom listener configured")
	// Output: Custom listener configured
}

// ExampleNewInMemoryCredentialStorage demonstrates thread-safe concurrent access
func ExampleNewInMemoryCredentialStorage() {
	logger := logging.NewLogger(nil)
	storage := auth.NewInMemoryCredentialStorage()
	fetcher := auth.NewHTTPCredentialFetcher(auth.HTTPCredentialFetcherConfig{
		APIKey:  "your-api-key",
		BaseURL: "https://sdk.split.io",
		Logger:  logger,
	})

	provider := auth.NewAuthProvider(fetcher, storage, &auth.NoOpAuthListener{})

	// Multiple goroutines can safely request credentials
	// Only one fetch will occur, all will receive the same credential
	done := make(chan bool, 10)

	for i := 0; i < 10; i++ {
		go func() {
			credential, err := provider.Credential()
			if err == nil && credential != nil {
				// Use credential
			}
			done <- true
		}()
	}

	// Wait for all goroutines
	for i := 0; i < 10; i++ {
		<-done
	}

	fmt.Println("All goroutines completed")
}
