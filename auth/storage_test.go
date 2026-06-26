package auth

import (
	"sync"
	"testing"
)

func TestInMemoryStorageGetEmpty(t *testing.T) {
	storage := NewInMemoryCredentialStorage()

	credential := storage.Get()

	if credential != nil {
		t.Errorf("expected nil from empty storage, got %v", credential)
	}
}

func TestInMemoryStoragePutAndGet(t *testing.T) {
	storage := NewInMemoryCredentialStorage()

	expected := &JwtCredential{
		Token:            "test-token",
		ExpiresAt:        1234567890,
		PushEnabled:      true,
		ConnDelaySeconds: 60,
	}

	storage.Put(expected)
	retrieved := storage.Get()

	if retrieved == nil {
		t.Fatal("expected credential, got nil")
	}

	if retrieved.Token != expected.Token {
		t.Errorf("expected token %s, got %s", expected.Token, retrieved.Token)
	}

	if retrieved.ExpiresAt != expected.ExpiresAt {
		t.Errorf("expected expiresAt %d, got %d", expected.ExpiresAt, retrieved.ExpiresAt)
	}

	if retrieved.PushEnabled != expected.PushEnabled {
		t.Errorf("expected pushEnabled %v, got %v", expected.PushEnabled, retrieved.PushEnabled)
	}
}

func TestInMemoryStorageRemove(t *testing.T) {
	storage := NewInMemoryCredentialStorage()

	credential := &JwtCredential{
		Token:     "test-token",
		ExpiresAt: 1234567890,
	}

	storage.Put(credential)

	if storage.Get() == nil {
		t.Fatal("expected credential after put")
	}

	storage.Remove()

	if storage.Get() != nil {
		t.Error("expected nil after remove")
	}
}

func TestInMemoryStorageOverwrite(t *testing.T) {
	storage := NewInMemoryCredentialStorage()

	first := &JwtCredential{
		Token:     "first-token",
		ExpiresAt: 1000,
	}

	second := &JwtCredential{
		Token:     "second-token",
		ExpiresAt: 2000,
	}

	storage.Put(first)
	storage.Put(second)

	retrieved := storage.Get()

	if retrieved == nil {
		t.Fatal("expected credential")
	}

	if retrieved.Token != "second-token" {
		t.Errorf("expected second token, got %s", retrieved.Token)
	}
}

func TestInMemoryStorageConcurrentAccess(t *testing.T) {
	storage := NewInMemoryCredentialStorage()

	var wg sync.WaitGroup
	const numGoroutines = 100

	// Concurrent puts
	wg.Add(numGoroutines)
	for i := 0; i < numGoroutines; i++ {
		go func(id int) {
			defer wg.Done()
			storage.Put(&JwtCredential{
				Token:     "token",
				ExpiresAt: int64(id),
			})
		}(i)
	}

	// Concurrent gets
	wg.Add(numGoroutines)
	for i := 0; i < numGoroutines; i++ {
		go func() {
			defer wg.Done()
			storage.Get()
		}()
	}

	// Concurrent removes
	wg.Add(numGoroutines)
	for i := 0; i < numGoroutines; i++ {
		go func() {
			defer wg.Done()
			storage.Remove()
		}()
	}

	wg.Wait()

	// Should not crash - that's the main test
}
