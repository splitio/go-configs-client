package auth

import "fmt"

// JwtCredential represents a JWT token with metadata
type JwtCredential struct {
	Token            string
	ExpiresAt        int64 // epoch seconds
	PushEnabled      bool
	ConnDelaySeconds int64
}

// AuthProvider encapsulates the provision of JWT credentials
type AuthProvider interface {
	// Credential returns a valid JWT credential, fetching a new one if needed
	Credential() (*JwtCredential, error)
	// Invalidate clears the cached credential
	Invalidate()
	// Stop stops the provider and any background fetching
	Stop()
}

// CredentialFetcher fetches credentials from the auth endpoint
type CredentialFetcher interface {
	// FetchCredential retrieves a new JWT from the auth service
	FetchCredential() (*JwtCredential, error)
}

// CredentialStorage is an in-memory cache for JWT credentials
type CredentialStorage interface {
	// Get returns the cached credential or nil if not present
	Get() *JwtCredential
	// Put stores a credential in cache
	Put(credential *JwtCredential)
	// Remove clears the cached credential
	Remove()
}

// TokenDeserializer deserializes JWT responses
type TokenDeserializer interface {
	// Deserialize parses the raw response body into a JwtCredential
	Deserialize(rawBody []byte) (*JwtCredential, error)
}

// AuthListener provides callbacks for auth events (for logging/monitoring)
type AuthListener interface {
	OnRequestStarted()
	OnReturnedFromStorage(credential *JwtCredential)
	OnExpiredOrInvalid()
	OnFetchStarted()
	OnFetchSucceeded(credential *JwtCredential)
	OnFetchFailed(err error)
	OnInvalidated()
}

// AuthException represents an authentication error
type AuthException struct {
	Message string
	Cause   error
}

func (e *AuthException) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Cause)
	}
	return e.Message
}

func (e *AuthException) Unwrap() error {
	return e.Cause
}

// NewAuthException creates a new AuthException
func NewAuthException(message string, cause error) *AuthException {
	return &AuthException{
		Message: message,
		Cause:   cause,
	}
}
