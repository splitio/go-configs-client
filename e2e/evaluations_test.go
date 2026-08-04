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
	"testing"

	"github.com/splitio/go-configs-client/v1/client"
	"github.com/splitio/go-configs-client/v1/settings"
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
func evaluateConfig(cli client.ConfigsClient, tc CSVTestCase) client.Config {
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

// setupMockServer creates a mock HTTP server for testing
func setupMockServer(t *testing.T, configsFile string) *httptest.Server {
	// Read configs JSON
	configsData, err := os.ReadFile(configsFile)
	if err != nil {
		t.Fatalf("Failed to read configs file: %v", err)
	}

	// Parse to get the till value for subsequent requests
	var configsResponse map[string]interface{}
	json.Unmarshal(configsData, &configsResponse)
	configs := configsResponse["configs"].(map[string]interface{})
	till := int64(configs["till"].(float64))

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Logf("[MOCK] %s %s", r.Method, r.URL.String())
		switch {
		// Mock auth endpoint
		case strings.Contains(r.URL.Path, "/auth"):
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			// Use a valid JWT token with proper base64-encoded payload
			// Payload: {"exp":9999999999,"iat":1734564290}
			token := "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjk5OTk5OTk5OTksImlhdCI6MTczNDU2NDI5MH0.mock-signature"
			fmt.Fprintf(w, `{"token":"%s","config":{"streaming":{"enabled":true,"delay":60}}}`, token)

		// Mock configs endpoint - initial fetch
		case strings.Contains(r.URL.Path, "/configs") && r.URL.Query().Get("since") == "-1":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write(configsData)

		// Mock configs endpoint - subsequent fetches (no updates)
		case strings.Contains(r.URL.Path, "/configs"):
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
			t.Logf("Unhandled request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusOK) // Return OK for unknown endpoints to avoid errors
		}
	}))
}
