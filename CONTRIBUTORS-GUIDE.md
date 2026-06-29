# Contributing to the Harness Go Configs SDK

The Harness Go Configs SDK is an open source project and we welcome feedback and contributions. The information below describes how to build the project, run the tests, and submit a Pull Request (PR).

## Development

### Development process

1. Fork the repository and create a topic branch from `main` branch. Please use a descriptive name for your branch.
2. Make sure you have Go 1.19 or later installed. Run `go version` to check your version.
3. Run `go mod download` to download all dependencies.
4. While developing, use descriptive messages in your commits. Avoid short or meaningless sentences like "fix bug".
5. Make sure to add tests for both positive and negative cases.
6. If your changes have any impact on the public API, make sure you update the relevant documentation and examples.
7. Run the linter script of the project and fix any issues you find.
8. Run the build script and make sure it runs with no errors.
9. Run all tests and make sure there are no failures.
10. `git push` your changes to GitHub within your topic branch.
11. Open a Pull Request(PR) from your forked repo and into the `main` branch of the original repository.
12. When creating your PR, please fill out all the fields of the PR template, as applicable, for the project.
13. Check for conflicts once the pull request is created to make sure your PR can be merged cleanly into `main`.
14. Keep an eye out for any feedback or comments from Split's SDK team.

### Building the SDK

The SDK can be built using the standard Go build tools:

```bash
# Build all packages
go build ./...

# Build with verbose output
go build -v ./...
```

You can also use the Makefile if available:

```bash
make build
```

### Running tests

The project includes unit tests and end-to-end (e2e) tests.

All tests can be run at once with the command:

```bash
# Run all tests
go test ./...

# Run tests with coverage
go test -cover ./...

# Run tests with race detection
go test -race ./...

# Run tests with verbose output
go test -v ./...

# Run only unit tests (exclude e2e)
go test $(go list ./... | grep -v /e2e)

# Run only e2e tests
go test ./e2e/...
```

You can also use the Makefile:

```bash
make test
```

For additional testing scripts or to get more insight on how these work, please refer to our [Makefile](Makefile).

### Linting and other useful checks

Consider running the linter script and fixing any issues before pushing your changes:

```bash
# Run golangci-lint
golangci-lint run

# Or if using make
make lint
```

The project uses `golangci-lint` for code quality checks. Make sure you have it installed:

```bash
# Install golangci-lint
go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
```

The linting configuration is defined in [.golangci.yml](.golangci.yml).

### Formatting

Go has built-in formatting tools. Make sure your code is properly formatted:

```bash
# Format all Go files
go fmt ./...

# Or use gofmt with specific options
gofmt -w .
```

### Debugging

If you want to debug your changes consuming it from another Go application, you can use Go modules' `replace` directive in your `go.mod`:

```go
replace github.com/splitio/go-configs-client => /path/to/your/local/go-configs-client
```

Then import the package as usual. For debugging, you can use:
- [Delve](https://github.com/go-delve/delve) - a debugger for Go
- Your IDE's built-in debugger (VS Code, GoLand, etc.)
- Standard Go debugging with `log` statements or `fmt.Printf`

# Contact

If you have any other questions or need to contact us directly in a private manner send us a note at sdks@split.io
