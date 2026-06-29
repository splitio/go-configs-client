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

// authResponse represents the auth service response structure (v3 format)
type authResponse struct {
	Token            string `json:"token"`
	PushEnabled      bool   `json:"pushEnabled"`
	ConnDelaySeconds int64  `json:"connDelaySeconds"`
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

	// Set defaults
	connDelaySeconds := response.ConnDelaySeconds
	if connDelaySeconds == 0 {
		connDelaySeconds = 60 // default value
	}

	return &JwtCredential{
		Token:            response.Token,
		ExpiresAt:        expiresAt,
		PushEnabled:      response.PushEnabled,
		ConnDelaySeconds: connDelaySeconds,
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
