package auth

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Mock fetcher for testing
type mockFetcher struct {
	credential *JwtCredential
	err        error
	callCount  int32
	delay      time.Duration
}

func (m *mockFetcher) FetchCredential() (*JwtCredential, error) {
	atomic.AddInt32(&m.callCount, 1)
	if m.delay > 0 {
		time.Sleep(m.delay)
	}
	if m.err != nil {
		return nil, m.err
	}
	return m.credential, nil
}

func (m *mockFetcher) getCallCount() int {
	return int(atomic.LoadInt32(&m.callCount))
}

// Mock listener for testing
type mockListener struct {
	requestStarted      int
	returnedFromStorage int
	expiredOrInvalid    int
	fetchStarted        int
	fetchSucceeded      int
	fetchFailed         int
	invalidated         int
	mu                  sync.Mutex
}

func (m *mockListener) OnRequestStarted() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requestStarted++
}

func (m *mockListener) OnReturnedFromStorage(*JwtCredential) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.returnedFromStorage++
}

func (m *mockListener) OnExpiredOrInvalid() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expiredOrInvalid++
}

func (m *mockListener) OnFetchStarted() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fetchStarted++
}

func (m *mockListener) OnFetchSucceeded(*JwtCredential) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fetchSucceeded++
}

func (m *mockListener) OnFetchFailed(error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fetchFailed++
}

func (m *mockListener) OnInvalidated() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.invalidated++
}

func TestAuthProviderReturnsValidCachedCredential(t *testing.T) {
	futureExpiry := time.Now().Unix() + 3600 // 1 hour from now
	cached := &JwtCredential{
		Token:            "cached-token",
		ExpiresAt:        futureExpiry,
		PushEnabled:      true,
		ConnDelaySeconds: 60,
	}

	storage := NewInMemoryCredentialStorage()
	storage.Put(cached)

	fetcher := &mockFetcher{}
	listener := &mockListener{}
	provider := NewAuthProvider(fetcher, storage, listener)

	credential, err := provider.Credential()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if credential.Token != "cached-token" {
		t.Errorf("expected cached token, got %s", credential.Token)
	}

	if fetcher.getCallCount() != 0 {
		t.Errorf("expected no fetch calls, got %d", fetcher.getCallCount())
	}

	if listener.returnedFromStorage != 1 {
		t.Errorf("expected 1 returnedFromStorage callback, got %d", listener.returnedFromStorage)
	}
}

func TestAuthProviderFetchesWhenCacheEmpty(t *testing.T) {
	futureExpiry := time.Now().Unix() + 3600
	fetched := &JwtCredential{
		Token:            "fetched-token",
		ExpiresAt:        futureExpiry,
		PushEnabled:      false,
		ConnDelaySeconds: 60,
	}

	storage := NewInMemoryCredentialStorage()
	fetcher := &mockFetcher{credential: fetched}
	listener := &mockListener{}
	provider := NewAuthProvider(fetcher, storage, listener)

	credential, err := provider.Credential()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if credential.Token != "fetched-token" {
		t.Errorf("expected fetched token, got %s", credential.Token)
	}

	if fetcher.getCallCount() != 1 {
		t.Errorf("expected 1 fetch call, got %d", fetcher.getCallCount())
	}

	if listener.fetchSucceeded != 1 {
		t.Errorf("expected 1 fetchSucceeded callback, got %d", listener.fetchSucceeded)
	}

	// Verify it was cached
	if storage.Get() == nil {
		t.Error("expected credential to be cached")
	}
}

func TestAuthProviderFetchesWhenCachedExpired(t *testing.T) {
	// Expired credential (past expiry)
	pastExpiry := time.Now().Unix() - 100
	expired := &JwtCredential{
		Token:            "expired-token",
		ExpiresAt:        pastExpiry,
		PushEnabled:      true,
		ConnDelaySeconds: 60,
	}

	storage := NewInMemoryCredentialStorage()
	storage.Put(expired)

	futureExpiry := time.Now().Unix() + 3600
	fresh := &JwtCredential{
		Token:            "fresh-token",
		ExpiresAt:        futureExpiry,
		PushEnabled:      false,
		ConnDelaySeconds: 60,
	}

	fetcher := &mockFetcher{credential: fresh}
	listener := &mockListener{}
	provider := NewAuthProvider(fetcher, storage, listener)

	credential, err := provider.Credential()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if credential.Token != "fresh-token" {
		t.Errorf("expected fresh token, got %s", credential.Token)
	}

	if listener.expiredOrInvalid != 1 {
		t.Errorf("expected 1 expiredOrInvalid callback, got %d", listener.expiredOrInvalid)
	}

	if fetcher.getCallCount() != 1 {
		t.Errorf("expected 1 fetch call, got %d", fetcher.getCallCount())
	}
}

func TestAuthProviderTreatsNearExpiryAsExpired(t *testing.T) {
	// Credential expiring within skew window (30 seconds)
	nearExpiry := time.Now().Unix() + 20 // 20 seconds from now
	nearExpired := &JwtCredential{
		Token:            "near-expired-token",
		ExpiresAt:        nearExpiry,
		PushEnabled:      true,
		ConnDelaySeconds: 60,
	}

	storage := NewInMemoryCredentialStorage()
	storage.Put(nearExpired)

	futureExpiry := time.Now().Unix() + 3600
	fresh := &JwtCredential{
		Token:            "fresh-token",
		ExpiresAt:        futureExpiry,
		PushEnabled:      false,
		ConnDelaySeconds: 60,
	}

	fetcher := &mockFetcher{credential: fresh}
	listener := &mockListener{}
	provider := NewAuthProvider(fetcher, storage, listener)

	credential, err := provider.Credential()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if credential.Token != "fresh-token" {
		t.Errorf("expected fresh token due to near expiry, got %s", credential.Token)
	}

	if fetcher.getCallCount() != 1 {
		t.Errorf("expected 1 fetch call, got %d", fetcher.getCallCount())
	}
}

func TestAuthProviderReturnsErrorOnFetchFailure(t *testing.T) {
	storage := NewInMemoryCredentialStorage()
	fetchErr := errors.New("network error")
	fetcher := &mockFetcher{err: fetchErr}
	listener := &mockListener{}
	provider := NewAuthProvider(fetcher, storage, listener)

	credential, err := provider.Credential()

	if err == nil {
		t.Fatal("expected error, got nil")
	}

	if credential != nil {
		t.Errorf("expected nil credential on error, got %v", credential)
	}

	if listener.fetchFailed != 1 {
		t.Errorf("expected 1 fetchFailed callback, got %d", listener.fetchFailed)
	}
}

func TestAuthProviderDeduplicatesConcurrentFetches(t *testing.T) {
	futureExpiry := time.Now().Unix() + 3600
	fetched := &JwtCredential{
		Token:            "fetched-token",
		ExpiresAt:        futureExpiry,
		PushEnabled:      false,
		ConnDelaySeconds: 60,
	}

	storage := NewInMemoryCredentialStorage()
	// Add delay to ensure goroutines overlap
	fetcher := &mockFetcher{
		credential: fetched,
		delay:      100 * time.Millisecond,
	}
	listener := &mockListener{}
	provider := NewAuthProvider(fetcher, storage, listener)

	// Launch 10 concurrent credential requests
	const numGoroutines = 10
	var wg sync.WaitGroup
	errors := make([]error, numGoroutines)
	credentials := make([]*JwtCredential, numGoroutines)

	wg.Add(numGoroutines)
	for i := 0; i < numGoroutines; i++ {
		go func(index int) {
			defer wg.Done()
			cred, err := provider.Credential()
			credentials[index] = cred
			errors[index] = err
		}(i)
	}

	wg.Wait()

	// All should succeed
	for i, err := range errors {
		if err != nil {
			t.Errorf("goroutine %d got error: %v", i, err)
		}
	}

	// All should get the same credential
	for i, cred := range credentials {
		if cred == nil {
			t.Errorf("goroutine %d got nil credential", i)
			continue
		}
		if cred.Token != "fetched-token" {
			t.Errorf("goroutine %d got wrong token: %s", i, cred.Token)
		}
	}

	// Only one fetch should have occurred
	if fetcher.getCallCount() != 1 {
		t.Errorf("expected 1 fetch call (deduplicated), got %d", fetcher.getCallCount())
	}
}

func TestAuthProviderInvalidate(t *testing.T) {
	futureExpiry := time.Now().Unix() + 3600
	cached := &JwtCredential{
		Token:            "cached-token",
		ExpiresAt:        futureExpiry,
		PushEnabled:      true,
		ConnDelaySeconds: 60,
	}

	storage := NewInMemoryCredentialStorage()
	storage.Put(cached)

	fetcher := &mockFetcher{}
	listener := &mockListener{}
	provider := NewAuthProvider(fetcher, storage, listener)

	// Verify it's cached
	if storage.Get() == nil {
		t.Fatal("expected credential to be cached")
	}

	// Invalidate
	provider.Invalidate()

	// Verify it's removed
	if storage.Get() != nil {
		t.Error("expected credential to be removed after invalidate")
	}

	if listener.invalidated != 1 {
		t.Errorf("expected 1 invalidated callback, got %d", listener.invalidated)
	}
}

func TestAuthProviderInvalidateWaitsForInFlightFetch(t *testing.T) {
	futureExpiry := time.Now().Unix() + 3600
	fetched := &JwtCredential{
		Token:            "fetched-token",
		ExpiresAt:        futureExpiry,
		PushEnabled:      false,
		ConnDelaySeconds: 60,
	}

	storage := NewInMemoryCredentialStorage()
	fetcher := &mockFetcher{
		credential: fetched,
		delay:      200 * time.Millisecond,
	}
	listener := &mockListener{}
	provider := NewAuthProvider(fetcher, storage, listener)

	// Start a fetch in the background
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		provider.Credential()
	}()

	// Give it time to start
	time.Sleep(50 * time.Millisecond)

	// Call invalidate - should wait for fetch to complete
	invalidateStarted := time.Now()
	provider.Invalidate()
	invalidateDuration := time.Since(invalidateStarted)

	// Should have waited for the fetch (at least 150ms remaining)
	if invalidateDuration < 100*time.Millisecond {
		t.Errorf("invalidate didn't wait for in-flight fetch: took %v", invalidateDuration)
	}

	wg.Wait()

	// Storage should be empty after invalidate
	if storage.Get() != nil {
		t.Error("expected credential to be removed after invalidate")
	}
}

func TestAuthProviderHandlesListenerPanic(t *testing.T) {
	futureExpiry := time.Now().Unix() + 3600
	fetched := &JwtCredential{
		Token:            "fetched-token",
		ExpiresAt:        futureExpiry,
		PushEnabled:      false,
		ConnDelaySeconds: 60,
	}

	storage := NewInMemoryCredentialStorage()
	fetcher := &mockFetcher{credential: fetched}

	// Create a listener that panics
	panicListener := &panicListener{}
	provider := NewAuthProvider(fetcher, storage, panicListener)

	// Should not panic despite listener panicking
	credential, err := provider.Credential()

	if err != nil {
		t.Fatalf("expected no error despite listener panic, got %v", err)
	}

	if credential == nil {
		t.Fatal("expected credential despite listener panic")
	}
}

// Listener that panics on every callback
type panicListener struct{}

func (p *panicListener) OnRequestStarted()                    { panic("panic on request started") }
func (p *panicListener) OnReturnedFromStorage(*JwtCredential) { panic("panic on returned from storage") }
func (p *panicListener) OnExpiredOrInvalid()                  { panic("panic on expired") }
func (p *panicListener) OnFetchStarted()                      { panic("panic on fetch started") }
func (p *panicListener) OnFetchSucceeded(*JwtCredential)      { panic("panic on fetch succeeded") }
func (p *panicListener) OnFetchFailed(error)                  { panic("panic on fetch failed") }
func (p *panicListener) OnInvalidated()                       { panic("panic on invalidated") }
