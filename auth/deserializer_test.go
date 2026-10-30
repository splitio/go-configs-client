package auth

import (
	"strings"
	"testing"
)

func TestJSONTokenDeserializerValidResponse(t *testing.T) {
	deserializer := NewJSONTokenDeserializer()

	// JWT with exp=1734567890 in payload
	// Header: {"alg":"HS256","typ":"JWT"}
	// Payload: {"exp":1734567890,"iat":1734564290}
	// eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjE3MzQ1Njc4OTAsImlhdCI6MTczNDU2NDI5MH0.signature
	rawBody := []byte(`{
		"token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjE3MzQ1Njc4OTAsImlhdCI6MTczNDU2NDI5MH0.signature",
		"pushEnabled": true,
		"connDelay": 120
	}`)

	credential, err := deserializer.Deserialize(rawBody)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if !strings.Contains(credential.Token, "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9") {
		t.Errorf("expected token to be set, got %s", credential.Token)
	}

	if credential.ExpiresAt != 1734567890 {
		t.Errorf("expected expiresAt 1734567890, got %d", credential.ExpiresAt)
	}

	if !credential.PushEnabled {
		t.Error("expected pushEnabled to be true")
	}

	if credential.ConnDelaySeconds != 120 {
		t.Errorf("expected connDelay 120, got %v", credential.ConnDelaySeconds)
	}
}

func TestJSONTokenDeserializerDefaultConnDelaySeconds(t *testing.T) {
	deserializer := NewJSONTokenDeserializer()

	// JWT with exp in payload
	rawBody := []byte(`{
		"token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjE3MzQ1Njc4OTAsImlhdCI6MTczNDU2NDI5MH0.sig",
		"pushEnabled": false
	}`)

	credential, err := deserializer.Deserialize(rawBody)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if credential.ConnDelaySeconds != 60 {
		t.Errorf("expected default connDelay 60, got %v", credential.ConnDelaySeconds)
	}
}

func TestJSONTokenDeserializerMinimalResponse(t *testing.T) {
	deserializer := NewJSONTokenDeserializer()

	// JWT with exp=9999999999
	rawBody := []byte(`{
		"token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjk5OTk5OTk5OTksImlhdCI6MTczNDU2NDI5MH0.sig"
	}`)

	credential, err := deserializer.Deserialize(rawBody)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if credential.ExpiresAt != 9999999999 {
		t.Errorf("expected exp 9999999999, got %d", credential.ExpiresAt)
	}

	if credential.PushEnabled {
		t.Error("expected pushEnabled to be false by default")
	}

	if credential.ConnDelaySeconds != 60 {
		t.Errorf("expected default connDelay 60, got %v", credential.ConnDelaySeconds)
	}
}

// TestJSONTokenDeserializerPushEnabledViaStreamingConfig covers auth backends that signal push
// capability through config.streaming.enabled instead of the legacy top-level pushEnabled field.
func TestJSONTokenDeserializerPushEnabledViaStreamingConfig(t *testing.T) {
	deserializer := NewJSONTokenDeserializer()

	rawBody := []byte(`{
		"token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjk5OTk5OTk5OTksImlhdCI6MTczNDU2NDI5MH0.sig",
		"config": {"streaming": {"enabled": true, "delay": 60}}
	}`)

	credential, err := deserializer.Deserialize(rawBody)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !credential.PushEnabled {
		t.Error("expected pushEnabled to be derived from config.streaming.enabled")
	}
}

// TestJSONTokenDeserializerTopLevelPushEnabledTakesPrecedence covers the case where both the
// legacy field and the newer nested field are present (shouldn't happen in practice, but the
// top-level field is the more explicit signal and must win).
func TestJSONTokenDeserializerTopLevelPushEnabledTakesPrecedence(t *testing.T) {
	deserializer := NewJSONTokenDeserializer()

	rawBody := []byte(`{
		"token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjk5OTk5OTk5OTksImlhdCI6MTczNDU2NDI5MH0.sig",
		"pushEnabled": false,
		"config": {"streaming": {"enabled": true}}
	}`)

	credential, err := deserializer.Deserialize(rawBody)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if credential.PushEnabled {
		t.Error("expected top-level pushEnabled=false to take precedence over config.streaming.enabled")
	}
}

func TestJSONTokenDeserializerInvalidJSON(t *testing.T) {
	deserializer := NewJSONTokenDeserializer()

	rawBody := []byte(`{invalid json`)

	_, err := deserializer.Deserialize(rawBody)

	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestJSONTokenDeserializerEmptyToken(t *testing.T) {
	deserializer := NewJSONTokenDeserializer()

	rawBody := []byte(`{
		"token": ""
	}`)

	_, err := deserializer.Deserialize(rawBody)

	if err == nil {
		t.Fatal("expected error for empty token")
	}
}

func TestJSONTokenDeserializerMissingToken(t *testing.T) {
	deserializer := NewJSONTokenDeserializer()

	rawBody := []byte(`{
		"pushEnabled": true
	}`)

	_, err := deserializer.Deserialize(rawBody)

	if err == nil {
		t.Fatal("expected error for missing token")
	}
}

func TestJSONTokenDeserializerInvalidExpiration(t *testing.T) {
	deserializer := NewJSONTokenDeserializer()

	// JWT with exp=0 (invalid)
	rawBody := []byte(`{
		"token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjAsImlhdCI6MTczNDU2NDI5MH0.sig"
	}`)

	_, err := deserializer.Deserialize(rawBody)

	if err == nil {
		t.Fatal("expected error for invalid expiration")
	}
}

func TestJSONTokenDeserializerNegativeExpiration(t *testing.T) {
	deserializer := NewJSONTokenDeserializer()

	// JWT with exp=-1 (invalid)
	rawBody := []byte(`{
		"token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOi0xLCJpYXQiOjE3MzQ1NjQyOTB9.sig"
	}`)

	_, err := deserializer.Deserialize(rawBody)

	if err == nil {
		t.Fatal("expected error for negative expiration")
	}
}

func TestJSONTokenDeserializerInvalidJWTFormat(t *testing.T) {
	deserializer := NewJSONTokenDeserializer()

	// Invalid JWT (not three parts)
	rawBody := []byte(`{
		"token": "invalid.jwt"
	}`)

	_, err := deserializer.Deserialize(rawBody)

	if err == nil {
		t.Fatal("expected error for invalid JWT format")
	}
}

// TestJSONTokenDeserializerConnDelay covers the connection delay in both auth response formats,
// including an explicit zero, which must not be replaced by the default.
func TestJSONTokenDeserializerConnDelay(t *testing.T) {
	const token = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjE3MzQ1Njc4OTAsImlhdCI6MTczNDU2NDI5MH0.sig"
	tests := []struct {
		name     string
		body     string
		expected int64
	}{
		{"v2 format", `{"token": "` + token + `", "pushEnabled": true, "connDelay": 30}`, 30},
		{"v3 format", `{"token": "` + token + `", "config": {"streaming": {"enabled": true, "delay": 90}}}`, 90},
		{"v2 zero", `{"token": "` + token + `", "pushEnabled": true, "connDelay": 0}`, 0},
		{"v3 zero", `{"token": "` + token + `", "config": {"streaming": {"enabled": true, "delay": 0}}}`, 0},
		{"v2 takes precedence", `{"token": "` + token + `", "connDelay": 30, "config": {"streaming": {"delay": 90}}}`, 30},
		{"streaming without delay", `{"token": "` + token + `", "config": {"streaming": {"enabled": true}}}`, 60},
		{"negative", `{"token": "` + token + `", "pushEnabled": true, "connDelay": -1}`, 60},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			credential, err := NewJSONTokenDeserializer().Deserialize([]byte(tc.body))
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if credential.ConnDelaySeconds != tc.expected {
				t.Errorf("expected connDelay %v, got %v", tc.expected, credential.ConnDelaySeconds)
			}
		})
	}
}
