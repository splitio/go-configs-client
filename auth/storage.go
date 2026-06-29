package auth

import "sync"

// InMemoryCredentialStorage is a thread-safe in-memory cache for JWT credentials
type InMemoryCredentialStorage struct {
	mu         sync.RWMutex
	credential *JwtCredential
}

// NewInMemoryCredentialStorage creates a new in-memory credential storage
func NewInMemoryCredentialStorage() *InMemoryCredentialStorage {
	return &InMemoryCredentialStorage{}
}

// Get returns the cached credential or nil if not present
func (s *InMemoryCredentialStorage) Get() *JwtCredential {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.credential
}

// Put stores a credential in cache
func (s *InMemoryCredentialStorage) Put(credential *JwtCredential) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.credential = credential
}

// Remove clears the cached credential
func (s *InMemoryCredentialStorage) Remove() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.credential = nil
}

var _ CredentialStorage = (*InMemoryCredentialStorage)(nil)
