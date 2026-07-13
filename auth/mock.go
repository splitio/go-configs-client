package auth

// MockAuthProvider is a mock implementation of AuthProvider for testing.
type MockAuthProvider struct {
	CredentialFunc func() (*JwtCredential, error)
	InvalidateFunc func()
	StopFunc       func()
}

// Credential returns a credential from the mock function.
func (m *MockAuthProvider) Credential() (*JwtCredential, error) {
	if m.CredentialFunc != nil {
		return m.CredentialFunc()
	}
	return &JwtCredential{Token: "mock-token"}, nil
}

// Invalidate calls the mock invalidate function.
func (m *MockAuthProvider) Invalidate() {
	if m.InvalidateFunc != nil {
		m.InvalidateFunc()
	}
}

// Stop calls the mock stop function.
func (m *MockAuthProvider) Stop() {
	if m.StopFunc != nil {
		m.StopFunc()
	}
}
