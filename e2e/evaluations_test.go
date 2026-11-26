package e2e

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/splitio/go-configs-client/client"
	"github.com/splitio/go-configs-client/settings"
)

// TestEvaluations runs the full e2e test suite using evaluations.configs.json and evaluations.expected-configs.csv
func TestEvaluations(t *testing.T) {
	// Setup mock server
	server := setupMockServer(t, "testdata/evaluations.configs.json")
	defer server.Close()

	// Create client
	cfg := settings.Default()
	cfg.Advanced.ConfigsURL = server.URL
	cfg.Advanced.AuthServiceURL = server.URL
	cfg.Advanced.EventsURL = server.URL
	cfg.Advanced.QueueSize = 250000
	cfg.BlockUntilReady = 15       // Increased timeout for segment synchronization
	cfg.LoggerConfig.LogLevel = 2  // WARNING level to reduce noise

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

	// Read and run CSV test cases
	testCases, err := readCSVTestCases("testdata/evaluations.expected-configs.csv")
	if err != nil {
		t.Fatalf("Failed to read test cases: %v", err)
	}

	t.Logf("Running %d evaluation test cases", len(testCases))

	failedTests := 0
	for i, tc := range testCases {
		t.Run(fmt.Sprintf("Case_%d_%s_%s", i+1, tc.ConfigName, tc.MatchingKey), func(t *testing.T) {
			result := evaluateConfig(cli, tc)

			if !compareConfigs(result, tc.ExpectedVariant, tc.ExpectedValue) {
				failedTests++
				t.Errorf("Config evaluation mismatch:\n"+
					"  Config: %s\n"+
					"  MatchingKey: %s\n"+
					"  BucketingKey: %s\n"+
					"  Attributes: %s\n"+
					"  Expected: variant=%s, value=%s\n"+
					"  Got: variant=%s, value=%s",
					tc.ConfigName, tc.MatchingKey, tc.BucketingKey, tc.Attributes,
					tc.ExpectedVariant, tc.ExpectedValue,
					result.Variant(), jsonString(result.Value()))
			}
		})
	}

	if failedTests > 0 {
		t.Logf("Failed %d out of %d test cases", failedTests, len(testCases))
	}
}

// TestTrafficAllocation runs traffic allocation bucketing test
func TestTrafficAllocation(t *testing.T) {
	// Setup mock server
	server := setupMockServer(t, "testdata/traffic-allocation.configs.json")
	defer server.Close()

	// Create client
	cfg := settings.Default()
	cfg.Advanced.ConfigsURL = server.URL
	cfg.Advanced.AuthServiceURL = server.URL
	cfg.Advanced.EventsURL = server.URL
	cfg.Advanced.QueueSize = 250000
	cfg.BlockUntilReady = 15       // Increased timeout for segment synchronization
	cfg.LoggerConfig.LogLevel = 2  // WARNING level to reduce noise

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

	// Read and run CSV test cases
	testCases, err := readCSVTestCases("testdata/traffic-allocation.expected-configs.csv")
	if err != nil {
		t.Fatalf("Failed to read test cases: %v", err)
	}

	t.Logf("Running %d traffic allocation test cases", len(testCases))

	failedTests := 0
	variantCounts := make(map[string]int)

	for _, tc := range testCases {
		result := evaluateConfig(cli, tc)
		variantCounts[result.Variant()]++

		if !compareConfigs(result, tc.ExpectedVariant, tc.ExpectedValue) {
			failedTests++
			if failedTests <= 10 { // Only log first 10 failures to avoid spam
				t.Logf("Traffic allocation mismatch for key %s: expected=%s, got=%s",
					tc.MatchingKey, tc.ExpectedVariant, result.Variant())
			}
		}
	}

	t.Logf("Variant distribution: %v", variantCounts)

	if failedTests > 0 {
		t.Errorf("Failed %d out of %d traffic allocation test cases", failedTests, len(testCases))
	}
}

// CSVTestCase represents a row from the CSV file
type CSVTestCase struct {
	ConfigName      string
	MatchingKey     string
	BucketingKey    string
	Attributes      string
	ExpectedVariant string
	ExpectedValue   string
}

// readCSVTestCases reads test cases from a CSV file
func readCSVTestCases(filename string) ([]CSVTestCase, error) {
	file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	reader := csv.NewReader(file)
	reader.Comma = ';'
	reader.FieldsPerRecord = -1 // Allow variable number of fields
	reader.TrimLeadingSpace = true
	reader.LazyQuotes = true

	var testCases []CSVTestCase
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}

		// Ensure we have at least 6 fields
		if len(record) < 6 {
			return nil, fmt.Errorf("invalid record with %d fields: %v", len(record), record)
		}

		testCases = append(testCases, CSVTestCase{
			ConfigName:      record[0],
			MatchingKey:     record[1],
			BucketingKey:    record[2],
			Attributes:      record[3],
			ExpectedVariant: record[4],
			ExpectedValue:   record[5],
		})
	}

	return testCases, nil
}

// evaluateConfig evaluates a config based on the test case
func evaluateConfig(cli *client.ConfigsClient, tc CSVTestCase) client.Config {
	// If no matching key, evaluate without target
	if tc.MatchingKey == "" {
		return cli.GetConfig(tc.ConfigName, nil, nil)
	}

	// Build target
	target := &client.Target{
		Key: client.Key{
			MatchingKey: tc.MatchingKey,
		},
	}

	// Add bucketing key if provided
	if tc.BucketingKey != "" {
		target.Key.BucketingKey = &tc.BucketingKey
	}

	// Parse and add attributes if provided
	if tc.Attributes != "" {
		var attrs map[string]interface{}
		if err := json.Unmarshal([]byte(tc.Attributes), &attrs); err == nil {
			// Convert JSON types to Go types expected by matchers
			target.Attributes = convertAttributeTypes(attrs)
		}
	}

	return cli.GetConfig(tc.ConfigName, target, nil)
}

// convertAttributeTypes converts JSON types to types expected by Split matchers
// - float64 → int64 for numeric values
// - []interface{} → []string for string arrays
func convertAttributeTypes(attrs map[string]interface{}) map[string]interface{} {
	converted := make(map[string]interface{})
	for key, value := range attrs {
		converted[key] = convertValue(value)
	}
	return converted
}

// convertValue converts a single attribute value to the expected type
func convertValue(value interface{}) interface{} {
	switch v := value.(type) {
	case float64:
		// Convert float64 to int64 if it's a whole number
		if v == float64(int64(v)) {
			intVal := int64(v)
			// For DATETIME matchers, the commons library expects attribute values in SECONDS
			// but the matcher boundaries are in MILLISECONDS. If this looks like a millisecond
			// timestamp (> 10 billion = after year 2286 in seconds, or after 1970 in ms),
			// convert to seconds by dividing by 1000.
			if intVal > 10000000000 {
				return intVal / 1000
			}
			return intVal
		}
		return v
	case []interface{}:
		// Convert []interface{} to []string if all elements are strings
		strSlice := make([]string, 0, len(v))
		for _, elem := range v {
			if str, ok := elem.(string); ok {
				strSlice = append(strSlice, str)
			} else {
				// If not all strings, return original
				return value
			}
		}
		return strSlice
	default:
		return value
	}
}

// compareConfigs compares the actual result with expected values
func compareConfigs(result client.Config, expectedVariant, expectedValue string) bool {
	// Compare variant
	if result.Variant() != expectedVariant {
		return false
	}

	// Compare value (as JSON)
	expectedJSON := normalizeJSON(expectedValue)
	actualJSON := normalizeJSON(jsonString(result.Value()))

	return expectedJSON == actualJSON
}

// normalizeJSON normalizes JSON strings for comparison
func normalizeJSON(jsonStr string) string {
	jsonStr = strings.TrimSpace(jsonStr)
	if jsonStr == "" {
		jsonStr = "{}"
	}

	// Parse and re-marshal to normalize formatting
	var data interface{}
	if err := json.Unmarshal([]byte(jsonStr), &data); err != nil {
		return jsonStr
	}

	normalized, err := json.Marshal(data)
	if err != nil {
		return jsonStr
	}

	return string(normalized)
}

// jsonString converts a value to JSON string
func jsonString(v map[string]interface{}) string {
	if v == nil {
		return "{}"
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// defaultMockAuthToken is a valid JWT with a proper base64-encoded payload:
// {"exp":9999999999,"iat":1734564290}. It carries no streaming capability, so it's only usable
// for backends that don't grant push (EnablePush swaps in a push-capable token).
const defaultMockAuthToken = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjk5OTk5OTk5OTksImlhdCI6MTczNDU2NDI5MH0.mock-signature"

// mockBackend is a mutable mock of the configs/auth/segments/events backend shared by the e2e
// suite. setupMockServer wraps it for callers that only need a fixed configs fixture; streaming
// tests reach for the richer surface (EnablePush, SetConfigs) directly.
type mockBackend struct {
	t *testing.T

	mu               sync.Mutex
	configsData      []byte
	till             int64
	pushEnabled      bool
	authToken        string
	fullResyncOnPoll bool // once set (via SetConfigs), every /configs poll serves configsData in full

	// configsRequests is signaled (non-blocking) once per /configs request, letting tests wait
	// for a specific fetch (e.g. the resync commons triggers right after streaming comes up)
	// without sleeping.
	configsRequests chan struct{}

	// requestCounts counts every request by endpoint kind (see requestKind), and failConfigsLeft
	// is how many upcoming /configs requests still get a 500. Single sync tests use both to prove
	// how many fetches happened and to exercise the failed-first-fetch retry.
	requestCounts   map[string]int
	failConfigsLeft int

	Server *httptest.Server
}

// newMockBackend reads configsFile once to seed the initial state, then serves it (and mutations
// applied later through EnablePush/SetConfigs) over a fresh httptest.Server.
func newMockBackend(t *testing.T, configsFile string) *mockBackend {
	configsData, err := os.ReadFile(configsFile)
	if err != nil {
		t.Fatalf("Failed to read configs file: %v", err)
	}
	return newMockBackendFromData(t, configsData)
}

// newMockBackendFromData seeds a mockBackend directly from an in-memory configs snapshot,
// bypassing the filesystem. Streaming tests use this to serve payloads built programmatically.
func newMockBackendFromData(t *testing.T, configsData []byte) *mockBackend {
	var configsResponse map[string]interface{}
	if err := json.Unmarshal(configsData, &configsResponse); err != nil {
		t.Fatalf("Failed to parse configs snapshot: %v", err)
	}
	configs := configsResponse["configs"].(map[string]interface{})
	till := int64(configs["till"].(float64))

	b := &mockBackend{
		t:               t,
		configsData:     configsData,
		till:            till,
		authToken:       defaultMockAuthToken,
		configsRequests: make(chan struct{}, 64),
		requestCounts:   make(map[string]int),
	}
	b.Server = httptest.NewServer(http.HandlerFunc(b.handle))
	return b
}

// EnablePush switches the mock auth endpoint to grant push/streaming capability, serving token
// in subsequent /auth responses instead of the default (non-push) token.
func (b *mockBackend) EnablePush(token string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pushEnabled = true
	b.authToken = token
}

// SetConfigs swaps the full configs snapshot served on /configs, and makes every subsequent
// /configs request - regardless of its `since` value - serve it in full. This models a backend
// state change that a client discovers on its next poll (e.g. after falling back from streaming).
func (b *mockBackend) SetConfigs(configsData []byte) {
	var configsResponse map[string]interface{}
	if err := json.Unmarshal(configsData, &configsResponse); err != nil {
		b.t.Fatalf("Failed to parse configs snapshot: %v", err)
	}
	configs := configsResponse["configs"].(map[string]interface{})
	till := int64(configs["till"].(float64))

	b.mu.Lock()
	defer b.mu.Unlock()
	b.configsData = configsData
	b.till = till
	b.fullResyncOnPoll = true
}

func (b *mockBackend) isFullResyncOnPoll() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.fullResyncOnPoll
}

// requestKind classifies a request path the same way handle routes it.
func requestKind(path string) string {
	switch {
	case strings.Contains(path, "/auth"):
		return "auth"
	case strings.Contains(path, "/configs"):
		return "configs"
	case strings.Contains(path, "/segmentChanges"):
		return "segments"
	case strings.Contains(path, "/events/bulk"):
		return "events"
	case strings.Contains(path, "/testImpressions/bulk"):
		return "impressions"
	default:
		return "other"
	}
}

// RequestCount returns how many requests of the given kind (auth, configs, segments, events,
// impressions, other) the backend has received so far.
func (b *mockBackend) RequestCount(kind string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.requestCounts[kind]
}

// FailNextConfigsRequests makes the next n /configs requests return 500.
func (b *mockBackend) FailNextConfigsRequests(n int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failConfigsLeft = n
}

// recordRequest counts the request and reports whether it must fail (injected /configs failure).
func (b *mockBackend) recordRequest(path string) (fail bool) {
	kind := requestKind(path)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.requestCounts[kind]++
	if kind == "configs" && b.failConfigsLeft > 0 {
		b.failConfigsLeft--
		return true
	}
	return false
}

func (b *mockBackend) signalConfigsRequest() {
	select {
	case b.configsRequests <- struct{}{}:
	default:
	}
}

// drainConfigsRequests discards any /configs request signals accumulated so far, establishing a
// clean baseline before waitForConfigsRequest waits for the next one.
func (b *mockBackend) drainConfigsRequests() {
	for {
		select {
		case <-b.configsRequests:
		default:
			return
		}
	}
}

// waitForConfigsRequest blocks until the next /configs request arrives, or fails the test after
// timeout. Used instead of sleeping to know when an async resync has reached the backend.
func (b *mockBackend) waitForConfigsRequest(t *testing.T, timeout time.Duration) {
	t.Helper()
	select {
	case <-b.configsRequests:
	case <-time.After(timeout):
		t.Fatalf("timed out waiting for a /configs request")
	}
}

func (b *mockBackend) handle(w http.ResponseWriter, r *http.Request) {
	b.t.Logf("[MOCK] %s %s", r.Method, r.URL.String())
	if b.recordRequest(r.URL.Path) {
		b.signalConfigsRequest()
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	switch {
	// Mock auth endpoint
	case strings.Contains(r.URL.Path, "/auth"):
		b.mu.Lock()
		token, pushEnabled := b.authToken, b.pushEnabled
		b.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, `{"token":"%s","pushEnabled":%t,"config":{"streaming":{"enabled":true,"delay":0}}}`, token, pushEnabled)

	// Mock configs endpoint - initial fetch, or any fetch once a full resync has been forced
	case strings.Contains(r.URL.Path, "/configs") && (r.URL.Query().Get("since") == "-1" || b.isFullResyncOnPoll()):
		b.signalConfigsRequest()
		b.mu.Lock()
		configsData := b.configsData
		b.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(configsData)

	// Mock configs endpoint - subsequent fetches (no updates)
	case strings.Contains(r.URL.Path, "/configs"):
		b.signalConfigsRequest()
		b.mu.Lock()
		till := b.till
		b.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, `{"configs":{"since":%d,"till":%d,"updated":[],"removed":[]}}`, till, till)

	// Mock segment endpoint - serve segment data from testdata
	case strings.Contains(r.URL.Path, "/segmentChanges") || strings.Contains(r.URL.Path, "/v1/segmentChanges"):
		// Extract segment name from URL path and since parameter
		// Path format: /api/v1/segmentChanges/{segmentName}?since={changeNumber}
		parts := strings.Split(r.URL.Path, "/")
		segmentName := parts[len(parts)-1]
		since := r.URL.Query().Get("since")

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)

		// If since=-1, this is initial fetch - load data from file
		if since == "-1" {
			segmentFile := fmt.Sprintf("testdata/segment-%s.json", segmentName)
			segmentData, err := os.ReadFile(segmentFile)
			if err != nil {
				// Segment file not found - return empty segment
				fmt.Fprintf(w, `{"name":"%s","since":-1,"till":1000,"added":[],"removed":[]}`, segmentName)
				return
			}
			w.Write(segmentData)
		} else {
			// Incremental fetch - no changes, return empty arrays with same since/till
			fmt.Fprintf(w, `{"name":"%s","since":%s,"till":%s,"added":[],"removed":[]}`, segmentName, since, since)
		}

	// Mock events endpoint
	case strings.Contains(r.URL.Path, "/events/bulk"):
		w.WriteHeader(http.StatusOK)

	// Mock impressions endpoint
	case strings.Contains(r.URL.Path, "/testImpressions/bulk"):
		w.WriteHeader(http.StatusOK)

	// Mock telemetry endpoints
	case strings.Contains(r.URL.Path, "/metrics"):
		w.WriteHeader(http.StatusOK)

	default:
		b.t.Logf("Unhandled request: %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusOK) // Return OK for unknown endpoints to avoid errors
	}
}

// setupMockServer creates a mock HTTP server for testing
func setupMockServer(t *testing.T, configsFile string) *httptest.Server {
	return newMockBackend(t, configsFile).Server
}
