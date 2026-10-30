package client

import (
	"errors"
	"net/http"
	"sync"

	"github.com/splitio/go-configs-client/auth"
	"github.com/splitio/go-split-commons/v10/dtos"
	"github.com/splitio/go-split-commons/v10/service"
)

// providerAuthClient adapts an auth.AuthProvider to the service.AuthClient interface expected by
// commons' push manager, so streaming reuses the SDK's credential instead of authenticating on its own.
type providerAuthClient struct {
	provider auth.AuthProvider

	mu     sync.Mutex
	issued bool
}

func newProviderAuthClient(provider auth.AuthProvider) service.AuthClient {
	return &providerAuthClient{provider: provider}
}

// Authenticate returns the credential already fetched during initialization on the first call.
// Subsequent calls (token refresh, streaming retries) invalidate the cached credential and fetch a new one.
func (a *providerAuthClient) Authenticate() (*dtos.Token, error) {
	a.mu.Lock()
	refresh := a.issued
	a.issued = true
	a.mu.Unlock()

	if refresh {
		a.provider.Invalidate()
	}

	credential, err := a.provider.Credential()
	if err != nil {
		if isUnauthorized(err) {
			return nil, &dtos.HTTPError{Code: http.StatusUnauthorized, Message: err.Error()}
		}
		return nil, err
	}

	return &dtos.Token{
		Token:       credential.Token,
		PushEnabled: credential.PushEnabled,
		ConnDelay:   credential.ConnDelaySeconds,
	}, nil
}

// isUnauthorized reports whether any AuthException in err's chain is the fetcher's "unauthorized"
// (HTTP 401) one. It has to walk the whole chain: the provider wraps the fetcher's error in a
// "failed to fetch credential" AuthException, so errors.As alone would only see the outer one.
func isUnauthorized(err error) bool {
	for ; err != nil; err = errors.Unwrap(err) {
		if authErr, ok := err.(*auth.AuthException); ok && authErr.Message == "unauthorized" {
			return true
		}
	}
	return false
}
