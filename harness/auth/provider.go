package auth

import (
	"sync"
	"time"
)

const (
	// SkewSeconds is the time buffer before expiration to treat credential as expired
	SkewSeconds = 30
)

// AuthProviderImpl is the main implementation of AuthProvider
type AuthProviderImpl struct {
	fetcher  CredentialFetcher
	storage  CredentialStorage
	listener AuthListener

	// For deduplicating concurrent fetch requests
	fetchMu      sync.Mutex
	fetchInFlight bool
	fetchCond    *sync.Cond

	// For coordinating invalidate with in-flight fetches
	invalidateMu sync.Mutex
}

// NewAuthProvider creates a new AuthProvider
func NewAuthProvider(
	fetcher CredentialFetcher,
	storage CredentialStorage,
	listener AuthListener,
) *AuthProviderImpl {
	provider := &AuthProviderImpl{
		fetcher:  fetcher,
		storage:  storage,
		listener: listener,
	}
	provider.fetchCond = sync.NewCond(&provider.fetchMu)
	return provider
}

// Credential returns a valid JWT credential, fetching a new one if needed
func (p *AuthProviderImpl) Credential() (*JwtCredential, error) {
	p.safeCallback(func() { p.listener.OnRequestStarted() })

	// Try to get from cache first
	cached := p.storage.Get()
	if cached != nil && p.isValid(cached) {
		p.safeCallback(func() { p.listener.OnReturnedFromStorage(cached) })
		return cached, nil
	}

	if cached != nil {
		p.safeCallback(func() { p.listener.OnExpiredOrInvalid() })
	}

	// Need to fetch - deduplicate concurrent requests
	return p.fetchWithDeduplication()
}

// Invalidate clears the cached credential
// If a fetch is in-flight, waits for it to complete before removing
func (p *AuthProviderImpl) Invalidate() {
	p.invalidateMu.Lock()
	defer p.invalidateMu.Unlock()

	// Wait for any in-flight fetch to complete
	p.fetchMu.Lock()
	for p.fetchInFlight {
		p.fetchCond.Wait()
	}
	p.fetchMu.Unlock()

	// Now safe to remove from storage
	p.storage.Remove()
	p.safeCallback(func() { p.listener.OnInvalidated() })
}

// isValid checks if a credential is still valid (not expired)
func (p *AuthProviderImpl) isValid(credential *JwtCredential) bool {
	now := time.Now().Unix()
	return now+SkewSeconds < credential.ExpiresAt
}

// fetchWithDeduplication ensures only one fetch happens at a time
func (p *AuthProviderImpl) fetchWithDeduplication() (*JwtCredential, error) {
	p.fetchMu.Lock()

	// If another goroutine is already fetching, wait for it
	if p.fetchInFlight {
		p.fetchCond.Wait() // Wait for the in-flight fetch to complete
		p.fetchMu.Unlock()

		// After waiting, check if we now have a valid credential
		cached := p.storage.Get()
		if cached != nil && p.isValid(cached) {
			return cached, nil
		}

		// If still not valid, this goroutine needs to fetch
		// Recursively call to handle the fetch
		return p.fetchWithDeduplication()
	}

	// We're the first to fetch - set the flag
	p.fetchInFlight = true
	p.fetchMu.Unlock()

	// Perform the fetch outside the lock
	credential, err := p.doFetch()

	// Mark fetch as complete and notify waiters
	p.fetchMu.Lock()
	p.fetchInFlight = false
	p.fetchCond.Broadcast()
	p.fetchMu.Unlock()

	return credential, err
}

// doFetch performs the actual credential fetch
func (p *AuthProviderImpl) doFetch() (*JwtCredential, error) {
	p.safeCallback(func() { p.listener.OnFetchStarted() })

	credential, err := p.fetcher.FetchCredential()
	if err != nil {
		p.safeCallback(func() { p.listener.OnFetchFailed(err) })
		return nil, NewAuthException("failed to fetch credential", err)
	}

	// Cache the credential
	p.storage.Put(credential)
	p.safeCallback(func() { p.listener.OnFetchSucceeded(credential) })

	return credential, nil
}

// safeCallback executes a listener callback, catching any panics to prevent breaking the auth flow
func (p *AuthProviderImpl) safeCallback(callback func()) {
	if p.listener == nil {
		return
	}

	defer func() {
		if r := recover(); r != nil {
			// Swallow panic - listener errors must not break auth flow
		}
	}()

	callback()
}

// Stop stops the auth provider and any background fetching
func (p *AuthProviderImpl) Stop() {
	// Stop the fetcher if it supports stopping
	if fetcher, ok := p.fetcher.(*HTTPCredentialFetcher); ok {
		fetcher.Stop()
	}
}

var _ AuthProvider = (*AuthProviderImpl)(nil)
