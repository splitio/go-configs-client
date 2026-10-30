package auth

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
)

// JSONTokenDeserializer deserializes JWT credentials from JSON
type JSONTokenDeserializer struct{}

// NewJSONTokenDeserializer creates a new JSON token deserializer
func NewJSONTokenDeserializer() *JSONTokenDeserializer {
	return &JSONTokenDeserializer{}
}

// defaultConnDelaySeconds is used when the auth response has no valid connection delay
const defaultConnDelaySeconds = 60

// authResponse represents the auth service response. It supports both formats:
//   - /v2/auth: {"pushEnabled": bool, "connDelay": number, "token": str}
//   - /v3/auth: {"config": {"streaming": {"enabled": bool, "delay": number}}, "token": str}
//
// The streaming fields are pointers because nil means "absent", triggering the fallbacks below.
type authResponse struct {
	Token       string `json:"token"`
	PushEnabled *bool  `json:"pushEnabled"`
	ConnDelay   *int64 `json:"connDelay"`
	Config      *struct {
		Streaming *struct {
			Enabled *bool  `json:"enabled"`
			Delay   *int64 `json:"delay"`
		} `json:"streaming"`
	} `json:"config"`
}

// pushEnabled resolves push capability from the legacy top-level field when present, falling back
// to config.streaming.enabled otherwise (defaulting to false if neither is present).
func (r *authResponse) pushEnabled() bool {
	if r.PushEnabled != nil {
		return *r.PushEnabled
	}
	if r.Config != nil && r.Config.Streaming != nil && r.Config.Streaming.Enabled != nil {
		return *r.Config.Streaming.Enabled
	}
	return false
}

// connDelay resolves the connection delay (in seconds) from the legacy top-level field when present,
// falling back to config.streaming.delay. Defaults to 60 if neither is present or the value is negative.
func (r *authResponse) connDelay() int64 {
	delay := r.ConnDelay
	if delay == nil && r.Config != nil && r.Config.Streaming != nil {
		delay = r.Config.Streaming.Delay
	}
	if delay == nil || *delay < 0 {
		return defaultConnDelaySeconds
	}
	return *delay
}

// jwtPayload represents the decoded JWT payload
type jwtPayload struct {
	Exp int64 `json:"exp"`
	Iat int64 `json:"iat"`
}

// Deserialize parses the raw response body into a JwtCredential
// It extracts expiration from the JWT token itself
func (d *JSONTokenDeserializer) Deserialize(rawBody []byte) (*JwtCredential, error) {
	var response authResponse
	if err := json.Unmarshal(rawBody, &response); err != nil {
		return nil, fmt.Errorf("failed to deserialize JWT response: %w", err)
	}

	if response.Token == "" {
		return nil, fmt.Errorf("token is empty in auth response")
	}

	// Extract expiration from JWT token
	expiresAt, err := extractExpiration(response.Token)
	if err != nil {
		return nil, fmt.Errorf("failed to extract expiration from JWT: %w", err)
	}

	return &JwtCredential{
		Token:            response.Token,
		ExpiresAt:        expiresAt,
		PushEnabled:      response.pushEnabled(),
		ConnDelaySeconds: response.connDelay(),
	}, nil
}

// extractExpiration decodes the JWT and extracts the expiration time
func extractExpiration(token string) (int64, error) {
	// JWT format: header.payload.signature
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return 0, fmt.Errorf("invalid JWT format")
	}

	// Decode the payload (second part)
	decodedPayload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return 0, fmt.Errorf("failed to decode JWT payload: %w", err)
	}

	var payload jwtPayload
	if err := json.Unmarshal(decodedPayload, &payload); err != nil {
		return 0, fmt.Errorf("failed to unmarshal JWT payload: %w", err)
	}

	if payload.Exp <= 0 {
		return 0, fmt.Errorf("invalid expiration in JWT payload")
	}

	return payload.Exp, nil
}

var _ TokenDeserializer = (*JSONTokenDeserializer)(nil)
