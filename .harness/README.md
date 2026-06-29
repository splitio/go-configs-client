# Harness CI Pipeline

This directory contains the Harness CI/CD pipeline configuration for the go-configs-client project.

## Pipeline: ci-pipeline.yaml

The CI pipeline runs on every push and pull request, executing the following stages:

### Test and Lint Stage

**Steps:**
1. **Setup Go Environment** - Verifies Go 1.22.5 is available
2. **Checkout go-split-commons** - Clones the specific commit (e6e0983) needed for dependencies
3. **Update go.mod** - Updates the replace directive to use the checked out dependency
4. **Go mod tidy** - Ensures module dependencies are clean
5. **Parallel Execution:**
   - **Run Tests** - Executes all tests with race detection and coverage (`go test -count=1 -race -coverprofile=coverage.out ./...`)
   - **Run Linters** - Runs golangci-lint with configured rules
6. **Extract Version** - Parses version from `harness/version.go`
7. **SonarQube Scan** - Runs code quality analysis (requires secrets)

### Platform Configuration

- **OS**: Linux
- **Architecture**: Amd64
- **Runtime**: Cloud
- **Caching**: Enabled for `/root/go/pkg/mod` (Go modules cache)

### Required Secrets

Configure these secrets in your Harness project:

- `SONAR_TOKEN` - Authentication token for SonarQube
- `SONAR_HOST_URL` - SonarQube server URL

### Codebase Configuration

- **Connector**: `account.Github_OAuth_1734564290143`
- **Repository**: `go-configs-client`
- **Trigger**: Automatic on branch changes

### Dependencies

This project uses an unreleased version of go-split-commons (commit e6e0983). The pipeline automatically checks out this specific commit to ensure compatibility. Once a new version is published, this can be simplified.

## Additional Configuration Files

- **`.golangci.yml`** - Linter configuration in the project root
- **`sonar-project.properties`** - SonarQube project configuration in the project root

## Local Testing

To test the pipeline steps locally:

```bash
# Run tests
go test -count=1 -race -coverprofile=coverage.out ./...

# Run linters
golangci-lint run --timeout=5m
```
