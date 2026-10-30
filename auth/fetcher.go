package auth

import (
	"fmt"
	"io"
	"math"
	"net/http"
	"sync"
	"time"

	"github.com/splitio/go-toolkit/v5/logging"
)

const (
	// Backoff configuration per MS1 spec
	// Spec: "Backoff starts at 1 second, capped at 1800 seconds (30 minutes)"
	InitialBackoffSeconds             = 1    // Start at 1 second
	MaxBackoffSeconds                 = 1800 // Cap at 30 minutes (1800 seconds)
	DefaultAuthFetchAttemptPeriod     = 2 * time.Hour

	// HTTP endpoints - v3 with capabilities for configs
	AuthEndpointPath = "/api/v3/auth?capabilities=config,aiconfig"
)

// HTTPCredentialFetcher fetches credentials from the Split auth service
type HTTPCredentialFetcher struct {
	apiKey                string
	baseURL               string
	client                *http.Client
	deserializer          TokenDeserializer
	logger                logging.LoggerInterface
	authFetchAttemptPeriod time.Duration
	sdkVersion            string
	stopChan              chan struct{}
	stopped               bool
	mu                    sync.Mutex
}

// HTTPCredentialFetcherConfig configures the HTTP credential fetcher
type HTTPCredentialFetcherConfig struct {
	APIKey                string
	BaseURL               string
	HTTPClient            *http.Client
	Deserializer          TokenDeserializer
	Logger                logging.LoggerInterface
	AuthFetchAttemptPeriod time.Duration
	SDKVersion            string
}

// NewHTTPCredentialFetcher creates a new HTTP credential fetcher
func NewHTTPCredentialFetcher(config HTTPCredentialFetcherConfig) *HTTPCredentialFetcher {
	if config.HTTPClient == nil {
		// Keep-alive is disabled so that every attempt uses a fresh connection: otherwise, when the server
		// closes a reused connection, net/http transparently re-sends the request without going through
		// our retry/backoff loop.
		// http.DefaultTransport may have been replaced by another library (e.g. tracing instrumentation)
		base, ok := http.DefaultTransport.(*http.Transport)
		if !ok {
			base = &http.Transport{Proxy: http.ProxyFromEnvironment}
		}
		transport := base.Clone()
		transport.DisableKeepAlives = true
		config.HTTPClient = &http.Client{
			Timeout:   30 * time.Second,
			Transport: transport,
		}
	}
	if config.Deserializer == nil {
		config.Deserializer = NewJSONTokenDeserializer()
	}
	if config.AuthFetchAttemptPeriod == 0 {
		config.AuthFetchAttemptPeriod = DefaultAuthFetchAttemptPeriod
	}

	return &HTTPCredentialFetcher{
		apiKey:                config.APIKey,
		baseURL:               config.BaseURL,
		client:                config.HTTPClient,
		deserializer:          config.Deserializer,
		logger:                config.Logger,
		authFetchAttemptPeriod: config.AuthFetchAttemptPeriod,
		sdkVersion:            config.SDKVersion,
		stopChan:              make(chan struct{}),
	}
}

// FetchCredential retrieves a new JWT from the auth service with retry logic
// Per spec: Infinite retries with exponential backoff (1s → 2s → 4s → ... → 1800s cap)
// For 401 errors: stops immediately (unauthorized API key)
func (f *HTTPCredentialFetcher) FetchCredential() (*JwtCredential, error) {
	// Check if already stopped
	f.mu.Lock()
	if f.stopped {
		f.mu.Unlock()
		return nil, NewAuthException("fetcher stopped", nil)
	}
	f.mu.Unlock()

	backoffSeconds := InitialBackoffSeconds
	attempt := 0

	// Infinite retry loop with exponential backoff - only exits on success, 401, or stop signal
	for {
		// Check stop signal before each retry
		select {
		case <-f.stopChan:
			f.logger.Info("Auth fetcher stopped, cancelling fetch")
			return nil, NewAuthException("fetcher stopped", nil)
		default:
		}

		// Wait before retry (skip on first attempt)
		if attempt > 0 {
			sleepDuration := time.Duration(backoffSeconds) * time.Second
			f.logger.Info(fmt.Sprintf("Auth fetch retry attempt %d after %v", attempt, sleepDuration))

			// Interruptible sleep - check stop signal during backoff
			select {
			case <-time.After(sleepDuration):
				// Continue after sleep
			case <-f.stopChan:
				f.logger.Info("Auth fetcher stopped during backoff")
				return nil, NewAuthException("fetcher stopped", nil)
			}

			// Double backoff for next retry, capped at MaxBackoffSeconds
			backoffSeconds = int(math.Min(float64(backoffSeconds*2), float64(MaxBackoffSeconds)))
		}

		credential, err := f.doFetch()
		if err == nil {
			if attempt > 0 {
				f.logger.Info(fmt.Sprintf("Auth fetch succeeded after %d retries", attempt))
			}
			return credential, nil
		}

		// Check if it's a 401 - exit immediately (unauthorized API key)
		if authErr, ok := err.(*AuthException); ok {
			if authErr.Message == "unauthorized" {
				f.logger.Error("Auth fetch failed with 401: API key not authorized. SDK synchronization disabled.")
				return nil, err
			}
		}

		// Log warning and continue infinite retry
		f.logger.Warning(fmt.Sprintf("Auth fetch attempt %d failed: %v (will retry with backoff)", attempt+1, err))
		attempt++
	}
}

// doFetch performs a single fetch attempt
func (f *HTTPCredentialFetcher) doFetch() (*JwtCredential, error) {
	url := f.baseURL + AuthEndpointPath

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, NewAuthException("failed to create auth request", err)
	}

	req.Header.Set("Authorization", "Bearer "+f.apiKey)
	req.Header.Set("Content-Type", "application/json")
	if f.sdkVersion != "" {
		req.Header.Set("x-harness-fme-sdk-version", f.sdkVersion)
	}

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, NewAuthException("auth request failed", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, NewAuthException("failed to read auth response", err)
	}

	// Handle HTTP error codes
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, &AuthException{
			Message: "unauthorized",
			Cause:   fmt.Errorf("received 401 from auth service"),
		}
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, NewAuthException(
			fmt.Sprintf("auth service returned status %d", resp.StatusCode),
			fmt.Errorf("response body: %s", string(body)),
		)
	}

	// Deserialize the response
	credential, err := f.deserializer.Deserialize(body)
	if err != nil {
		return nil, NewAuthException("failed to deserialize auth response", err)
	}

	return credential, nil
}

// Stop stops the fetcher and cancels any in-progress or future fetch attempts
func (f *HTTPCredentialFetcher) Stop() {
	f.mu.Lock()
	defer f.mu.Unlock()

	if !f.stopped {
		f.stopped = true
		close(f.stopChan)
		f.logger.Info("Auth fetcher stopped")
	}
}

var _ CredentialFetcher = (*HTTPCredentialFetcher)(nil)
