package auth

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/splitio/go-toolkit/v5/logging"
)

// TestAuthBackoffConstants verifies that backoff constants match the spec
func TestAuthBackoffConstants(t *testing.T) {
	t.Run("InitialBackoffSeconds is 1 per spec", func(t *testing.T) {
		if InitialBackoffSeconds != 1 {
			t.Errorf("expected InitialBackoffSeconds = 1 (per spec), got %d", InitialBackoffSeconds)
		}
	})

	t.Run("MaxBackoffSeconds is 1800 per spec", func(t *testing.T) {
		if MaxBackoffSeconds != 1800 {
			t.Errorf("expected MaxBackoffSeconds = 1800 (30 minutes per spec), got %d", MaxBackoffSeconds)
		}
	})
}

// TestAuthFetchSuccess verifies successful auth fetch
func TestAuthFetchSuccess(t *testing.T) {
	logger := logging.NewLogger(nil)

	t.Run("succeeds on first attempt", func(t *testing.T) {
		attemptCount := int32(0)

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&attemptCount, 1)

			// Verify request format
			if r.Method != "GET" {
				t.Errorf("expected GET request, got %s", r.Method)
			}

			authHeader := r.Header.Get("Authorization")
			if !strings.HasPrefix(authHeader, "Bearer ") {
				t.Errorf("expected Bearer token in Authorization header, got %s", authHeader)
			}

			// Return success
			// JWT token format: header.payload.signature
			// payload is base64url-encoded: {"exp":9999999999,"iat":1234567890}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, `{
				"token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjk5OTk5OTk5OTksImlhdCI6MTIzNDU2Nzg5MH0.signature",
				"pushEnabled": false
			}`)
		}))
		defer server.Close()

		fetcher := NewHTTPCredentialFetcher(HTTPCredentialFetcherConfig{
			APIKey:   "test-api-key",
			BaseURL:  server.URL,
			Logger:   logger,
		})

		credential, err := fetcher.FetchCredential()

		if err != nil {
			t.Fatalf("expected success, got error: %v", err)
		}

		if credential == nil {
			t.Fatal("expected non-nil credential")
		}

		if credential.Token == "" {
			t.Error("expected non-empty token")
		}

		count := atomic.LoadInt32(&attemptCount)
		if count != 1 {
			t.Errorf("expected exactly 1 attempt for immediate success, got %d", count)
		}
	})

	t.Run("stops immediately on 401 unauthorized", func(t *testing.T) {
		attemptCount := int32(0)

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&attemptCount, 1)
			// Always return 401
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error": "unauthorized"}`)
		}))
		defer server.Close()

		fetcher := NewHTTPCredentialFetcher(HTTPCredentialFetcherConfig{
			APIKey:   "bad-key",
			BaseURL:  server.URL,
			Logger:   logger,
		})

		credential, err := fetcher.FetchCredential()

		if err == nil {
			t.Fatal("expected error for 401, got nil")
		}

		if credential != nil {
			t.Error("expected nil credential for 401")
		}

		// Should fail immediately without retry
		count := atomic.LoadInt32(&attemptCount)
		if count != 1 {
			t.Errorf("expected exactly 1 attempt for 401, got %d", count)
		}
	})

	t.Run("retries on transient errors", func(t *testing.T) {
		attemptCount := int32(0)

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			count := atomic.AddInt32(&attemptCount, 1)

			if count == 1 {
				// First attempt fails
				w.WriteHeader(http.StatusInternalServerError)
				return
			}

			// Second attempt succeeds
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, `{
				"token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjk5OTk5OTk5OTksImlhdCI6MTIzNDU2Nzg5MH0.signature",
				"pushEnabled": false
			}`)
		}))
		defer server.Close()

		fetcher := NewHTTPCredentialFetcher(HTTPCredentialFetcherConfig{
			APIKey:   "test-key",
			BaseURL:  server.URL,
			Logger:   logger,
		})

		credential, err := fetcher.FetchCredential()

		if err != nil {
			t.Fatalf("expected success after retry, got error: %v", err)
		}

		if credential == nil {
			t.Fatal("expected non-nil credential")
		}

		count := atomic.LoadInt32(&attemptCount)
		if count != 2 {
			t.Errorf("expected exactly 2 attempts (1 failure + 1 success), got %d", count)
		}
	})

	t.Run("sends SDK version header", func(t *testing.T) {
		var receivedHeader string

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Capture the SDK version header
			receivedHeader = r.Header.Get("x-harness-fme-sdk-version")

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, `{
				"token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjk5OTk5OTk5OTksImlhdCI6MTIzNDU2Nzg5MH0.signature",
				"pushEnabled": false
			}`)
		}))
		defer server.Close()

		fetcher := NewHTTPCredentialFetcher(HTTPCredentialFetcherConfig{
			APIKey:     "test-key",
			BaseURL:    server.URL,
			Logger:     logger,
			SDKVersion: "go-configs-1.0.0",
		})

		_, err := fetcher.FetchCredential()

		if err != nil {
			t.Fatalf("expected success, got error: %v", err)
		}

		if receivedHeader != "go-configs-1.0.0" {
			t.Errorf("expected SDK version header 'go-configs-1.0.0', got '%s'", receivedHeader)
		}
	})
}
