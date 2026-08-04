package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/splitio/go-configs-client/v1/auth"
	"github.com/splitio/go-split-commons/v10/conf"
	"github.com/splitio/go-split-commons/v10/dtos"
	"github.com/splitio/go-split-commons/v10/service"
	"github.com/splitio/go-toolkit/v5/logging"
)

// mockSegmentAuthProvider is a flexible mock for testing with function hooks
type mockSegmentAuthProvider struct {
	credentialFunc func() (*auth.JwtCredential, error)
	invalidateFunc func()
	invalidateCount int
}

func (m *mockSegmentAuthProvider) Credential() (*auth.JwtCredential, error) {
	if m.credentialFunc != nil {
		return m.credentialFunc()
	}
	// Default credential
	return &auth.JwtCredential{
		Token:            "test-jwt-token",
		ExpiresAt:        time.Now().Unix() + 3600,
		PushEnabled:      false,
		ConnDelaySeconds: 60,
	}, nil
}

func (m *mockSegmentAuthProvider) Invalidate() {
	m.invalidateCount++
	if m.invalidateFunc != nil {
		m.invalidateFunc()
	}
}

func (m *mockSegmentAuthProvider) Stop() {
	// No-op for mock
}

func TestSegmentFetcher_FetchSuccess(t *testing.T) {
	// Setup mock server
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Verify request
		if r.URL.Path != "/api/v1/segmentChanges/employees" {
			t.Errorf("Expected path /api/v1/segmentChanges/employees, got %s", r.URL.Path)
		}
		if r.URL.Query().Get("since") != "100" {
			t.Errorf("Expected since=100, got %s", r.URL.Query().Get("since"))
		}
		if r.Header.Get("Authorization") == "" {
			t.Error("Expected Authorization header")
		}
		if r.Header.Get("x-harness-fme-sdk-version") == "" {
			t.Error("Expected x-harness-fme-sdk-version header")
		}
		if r.Header.Get("SplitSDKVersion") != "" {
			t.Error("SplitSDKVersion header should be removed")
		}

		// Return mock response
		response := dtos.SegmentChangesDTO{
			Name:    "employees",
			Since:   100,
			Till:    150,
			Added:   []string{"user-123", "user-456"},
			Removed: []string{"user-789"},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()

	// Create mock auth provider
	mockAuth := &mockSegmentAuthProvider{
		credentialFunc: func() (*auth.JwtCredential, error) {
			return &auth.JwtCredential{Token: "test-jwt-token"}, nil
		},
	}

	// Create fetcher
	cfg := conf.AdvancedConfig{
		SdkURL: server.URL,
	}
	metadata := dtos.Metadata{
		SDKVersion: "GoConfigs-1.0.0",
	}
	logger := logging.NewLogger(nil)
	fetcher := NewSegmentFetcher(mockAuth, logger, cfg, metadata)

	// Fetch segment
	fetchOptions := service.MakeSegmentRequestParams().WithChangeNumber(100)
	result, err := fetcher.Fetch("employees", fetchOptions)

	// Verify
	if err != nil {
		t.Fatalf("Expected no error, got %v", err)
	}
	if result.Name != "employees" {
		t.Errorf("Expected name=employees, got %s", result.Name)
	}
	if result.Since != 100 {
		t.Errorf("Expected since=100, got %d", result.Since)
	}
	if result.Till != 150 {
		t.Errorf("Expected till=150, got %d", result.Till)
	}
	if len(result.Added) != 2 {
		t.Errorf("Expected 2 added keys, got %d", len(result.Added))
	}
	if len(result.Removed) != 1 {
		t.Errorf("Expected 1 removed key, got %d", len(result.Removed))
	}
}

func TestSegmentFetcher_Fetch401Retry(t *testing.T) {
	callCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		if callCount == 1 {
			// First call: return 401
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte("401 Unauthorized"))
			return
		}
		// Second call: return success
		response := dtos.SegmentChangesDTO{
			Name:  "employees",
			Since: -1,
			Till:  100,
			Added: []string{"user-123"},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()

	mockAuth := &mockSegmentAuthProvider{
		credentialFunc: func() (*auth.JwtCredential, error) {
			return &auth.JwtCredential{Token: "test-jwt-token"}, nil
		},
	}

	cfg := conf.AdvancedConfig{
		SdkURL: server.URL,
	}
	metadata := dtos.Metadata{
		SDKVersion: "GoConfigs-1.0.0",
	}
	logger := logging.NewLogger(nil)
	fetcher := NewSegmentFetcher(mockAuth, logger, cfg, metadata)

	fetchOptions := service.MakeSegmentRequestParams().WithChangeNumber(-1)
	result, err := fetcher.Fetch("employees", fetchOptions)

	// Verify retry worked
	if err != nil {
		t.Fatalf("Expected no error after retry, got %v", err)
	}
	if callCount != 2 {
		t.Errorf("Expected 2 HTTP calls (401 + retry), got %d", callCount)
	}
	if mockAuth.invalidateCount != 1 {
		t.Errorf("Expected 1 invalidate call, got %d", mockAuth.invalidateCount)
	}
	if result.Name != "employees" {
		t.Errorf("Expected name=employees, got %s", result.Name)
	}
}

func TestSegmentFetcher_Fetch404Error(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte("404 Segment not found"))
	}))
	defer server.Close()

	mockAuth := &mockSegmentAuthProvider{
		credentialFunc: func() (*auth.JwtCredential, error) {
			return &auth.JwtCredential{Token: "test-jwt-token"}, nil
		},
	}

	cfg := conf.AdvancedConfig{
		SdkURL: server.URL,
	}
	metadata := dtos.Metadata{
		SDKVersion: "GoConfigs-1.0.0",
	}
	logger := logging.NewLogger(nil)
	fetcher := NewSegmentFetcher(mockAuth, logger, cfg, metadata)

	fetchOptions := service.MakeSegmentRequestParams().WithChangeNumber(-1)
	result, err := fetcher.Fetch("nonexistent", fetchOptions)

	// Verify error is returned
	if err == nil {
		t.Fatal("Expected error for 404, got nil")
	}
	if result != nil {
		t.Errorf("Expected nil result for 404, got %+v", result)
	}
}

func TestSegmentFetcher_FetchMalformedJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte("{ invalid json }"))
	}))
	defer server.Close()

	mockAuth := &mockSegmentAuthProvider{
		credentialFunc: func() (*auth.JwtCredential, error) {
			return &auth.JwtCredential{Token: "test-jwt-token"}, nil
		},
	}

	cfg := conf.AdvancedConfig{
		SdkURL: server.URL,
	}
	metadata := dtos.Metadata{
		SDKVersion: "GoConfigs-1.0.0",
	}
	logger := logging.NewLogger(nil)
	fetcher := NewSegmentFetcher(mockAuth, logger, cfg, metadata)

	fetchOptions := service.MakeSegmentRequestParams().WithChangeNumber(-1)
	result, err := fetcher.Fetch("employees", fetchOptions)

	// Verify error is returned
	if err == nil {
		t.Fatal("Expected error for malformed JSON, got nil")
	}
	if result != nil {
		t.Errorf("Expected nil result for malformed JSON, got %+v", result)
	}
}
