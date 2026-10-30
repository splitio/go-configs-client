package client

import (
	"errors"
	"net/http"
	"testing"

	"github.com/splitio/go-configs-client/auth"
	"github.com/splitio/go-split-commons/v10/dtos"
)

// stubAuthProvider returns a fresh credential after each Invalidate and counts the calls.
type stubAuthProvider struct {
	err         error
	invalidated int
	credentials int
}

func (s *stubAuthProvider) Credential() (*auth.JwtCredential, error) {
	s.credentials++
	if s.err != nil {
		return nil, s.err
	}
	return &auth.JwtCredential{Token: "token", PushEnabled: true, ConnDelaySeconds: 3}, nil
}
func (s *stubAuthProvider) Invalidate() { s.invalidated++ }
func (s *stubAuthProvider) Stop()       {}

func TestProviderAuthClient(t *testing.T) {
	t.Run("first call reuses the cached credential, later calls invalidate it", func(t *testing.T) {
		provider := &stubAuthProvider{}
		client := newProviderAuthClient(provider)

		token, err := client.Authenticate()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if token.Token != "token" || !token.PushEnabled || token.ConnDelay != 3 {
			t.Errorf("unexpected token: %+v", token)
		}
		if provider.invalidated != 0 {
			t.Errorf("first call must not invalidate, got %d invalidations", provider.invalidated)
		}

		if _, err := client.Authenticate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if provider.invalidated != 1 {
			t.Errorf("second call must invalidate once, got %d", provider.invalidated)
		}
	})

	t.Run("maps unauthorized to HTTP 401", func(t *testing.T) {
		client := newProviderAuthClient(&stubAuthProvider{err: &auth.AuthException{Message: "unauthorized"}})

		_, err := client.Authenticate()
		var httpErr *dtos.HTTPError
		if !errors.As(err, &httpErr) || httpErr.Code != http.StatusUnauthorized {
			t.Errorf("expected HTTPError 401, got %v", err)
		}
	})

	t.Run("maps unauthorized wrapped by the provider to HTTP 401", func(t *testing.T) {
		wrapped := auth.NewAuthException("failed to fetch credential", &auth.AuthException{Message: "unauthorized"})
		client := newProviderAuthClient(&stubAuthProvider{err: wrapped})

		_, err := client.Authenticate()
		var httpErr *dtos.HTTPError
		if !errors.As(err, &httpErr) || httpErr.Code != http.StatusUnauthorized {
			t.Errorf("expected HTTPError 401, got %v", err)
		}
	})

	t.Run("propagates other errors", func(t *testing.T) {
		boom := errors.New("boom")
		client := newProviderAuthClient(&stubAuthProvider{err: boom})

		if _, err := client.Authenticate(); !errors.Is(err, boom) {
			t.Errorf("expected boom, got %v", err)
		}
	})
}
