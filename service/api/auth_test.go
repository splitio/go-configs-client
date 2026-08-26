package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/splitio/go-split-commons/v10/conf"
	"github.com/splitio/go-split-commons/v10/dtos"
	"github.com/splitio/go-toolkit/v5/logging"
)

func TestConfigsAuthAPIClient(t *testing.T) {
	t.Run("uses correct auth endpoint URL", func(t *testing.T) {
		logger := logging.NewLogger(nil)

		var receivedURL string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			receivedURL = r.URL.String()

			// Verify the correct path is used (with /api prefix)
			if !strings.Contains(r.URL.Path, "/api/v3/auth") {
				t.Errorf("Expected path to contain '/api/v3/auth', got: %s", r.URL.Path)
			}

			// Verify capabilities parameter
			if r.URL.Query().Get("capabilities") != "config,aiconfig" {
				t.Errorf("Expected capabilities=config,aiconfig, got: %s", r.URL.Query().Get("capabilities"))
			}

			// Return a valid token response
			response := `{
				"token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.test.token",
				"pushEnabled": false,
				"connDelay": 60
			}`
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, response)
		}))
		defer server.Close()

		cfg := conf.AdvancedConfig{
			AuthServiceURL: server.URL,
		}
		metadata := dtos.Metadata{
			SDKVersion: "GoConfigs-1.0.0",
		}

		client := NewConfigsAuthAPIClient("test-api-key", cfg, logger, metadata)
		token, err := client.Authenticate()

		if err != nil {
			t.Fatalf("Authenticate failed: %v", err)
		}

		if token == nil {
			t.Fatal("Expected non-nil token")
		}

		if token.Token == "" {
			t.Error("Expected token string to be set")
		}

		// Verify the URL format
		if receivedURL == "" {
			t.Error("No request was made to the server")
		}

		// The URL should be /api/v3/auth?capabilities=config,aiconfig
		expectedPath := "/api/v3/auth"
		if !strings.HasPrefix(receivedURL, expectedPath) {
			t.Errorf("Expected URL to start with %s, got: %s", expectedPath, receivedURL)
		}

		t.Logf("Auth request URL: %s", receivedURL)
	})

	t.Run("handles authentication errors", func(t *testing.T) {
		logger := logging.NewLogger(nil)

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, "Unauthorized")
		}))
		defer server.Close()

		cfg := conf.AdvancedConfig{
			AuthServiceURL: server.URL,
		}
		metadata := dtos.Metadata{
			SDKVersion: "GoConfigs-1.0.0",
		}

		client := NewConfigsAuthAPIClient("invalid-api-key", cfg, logger, metadata)
		token, err := client.Authenticate()

		if err == nil {
			t.Error("Expected error for unauthorized request")
		}

		if token != nil {
			t.Error("Expected nil token on error")
		}
	})

	t.Run("handles invalid JSON response", func(t *testing.T) {
		logger := logging.NewLogger(nil)

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, "invalid json")
		}))
		defer server.Close()

		cfg := conf.AdvancedConfig{
			AuthServiceURL: server.URL,
		}
		metadata := dtos.Metadata{
			SDKVersion: "GoConfigs-1.0.0",
		}

		client := NewConfigsAuthAPIClient("test-api-key", cfg, logger, metadata)
		token, err := client.Authenticate()

		if err == nil {
			t.Error("Expected error for invalid JSON")
		}

		if token != nil {
			t.Error("Expected nil token on JSON parse error")
		}
	})
}
