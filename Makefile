.PHONY: test test-race test-ci test-coverage clean help

# Run all tests
test:
	go test ./...

# Run tests with race detector
test-race:
	go test ./... -race

# Run tests for CI (with count=1 to prevent caching)
test-ci:
	go test ./... -count=1 -race

# Run tests with coverage
test-coverage:
	go test ./... -race -coverprofile=coverage.out
	go tool cover -html=coverage.out -o coverage.html

# Clean generated files
clean:
	rm -f coverage.out coverage.html

# Show help
help:
	@echo "Available targets:"
	@echo "  make test          - Run all tests (~10s)"
	@echo "  make test-race     - Run tests with race detector (~10s)"
	@echo "  make test-ci       - Run tests for CI (with -count=1 -race)"
	@echo "  make test-coverage - Run tests with coverage report"
	@echo "  make clean         - Remove generated files"
