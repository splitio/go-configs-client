# E2E Tests for Go Configs Client

This directory contains end-to-end tests for the FME Configs SDK using standardized test data from `sdk-tools/sdk-configs/e2e-tests`.

## Test Files

- `evaluations_test.go` - Config evaluation logic (191 test cases) and traffic allocation (234,937 test cases)
- `concurrency_test.go` - Concurrency and race conditions (10,000+ operations)
- `impressions_test.go` - Impression recording (OPTIMIZED/DEBUG modes)
<<<<<<< HEAD
- `singlesync_test.go` - `singleSync` sync mode (one sync at init, no streaming or polling, reporting, retry) and regression for the other modes
=======
- `aiconfigs_test.go` - AI configs received and parsed, in both schemas (current and legacy), including the aliases between them
>>>>>>> development

### Test Data
- `testdata/` - Test data files from sdk-tools:
  - `evaluations.configs.json` - Config definitions covering all matcher types
  - `evaluations.expected-configs.csv` - Expected results (delimiter: `;`)
  - `traffic-allocation.configs.json` - Traffic allocation config
  - `traffic-allocation.expected-configs.csv` - Expected bucketing (~235k test cases)
- `testdata/ai-configs.configs.json` - AI configs (full, minimal, sparse, legacy, mixed). This file is written by hand, not taken from sdk-tools, so the copy step below must not overwrite it.

## Running Tests

```bash
# Run all e2e tests (~10 seconds)
go test ./e2e/...

# With race detector
go test ./e2e/... -race

# From project root (recommended)
go test ./... -count=1 -race
```

All tests complete in approximately 10 seconds.

### Available Tests
- ✅ **Evaluation tests** (191 test cases) - All matcher types, targeting rules
- ✅ **Traffic allocation** (234,937 test cases) - Bucketing distribution
- ✅ **Concurrency tests** (10,000+ operations) - Thread-safety, race conditions
- ✅ **Impression tests** - OPTIMIZED and DEBUG modes
<<<<<<< HEAD
- ✅ **Sync mode tests** - `singleSync`, plus `streaming` and `polling` regression (`go test ./e2e -run "TestSingleSync|TestSyncModeRegression" -v`, about 8s because it waits past the polling rate)
=======
- ✅ **AI config tests** - Both schemas, their aliases and precedence, typed and untyped `GetAiConfig`
>>>>>>> development

## Test Structure

The tests follow the pattern described in the SDK tools README:

1. **Setup mock server** - Mocks `/v1/configs`, `/auth`, and `/segmentChanges` endpoints
2. **Initialize client** - Creates SDK client pointing to mock server
3. **Wait for ready** - Blocks until SDK synchronization completes
4. **Read CSV test cases** - Parses expected evaluation results
5. **Execute evaluations** - Calls `GetConfig` for each test case
6. **Assert results** - Compares actual vs expected variant and value
7. **Cleanup** - Destroys client

## CSV Format

Test cases are defined in CSV files with `;` delimiter:

```
configName;matchingKey;bucketingKey;attributes;expectedVariant;expectedValue
```

- `configName` - Config to evaluate
- `matchingKey` - Matching key (empty = no target)
- `bucketingKey` - Bucketing key (empty = use matching key)
- `attributes` - JSON object of attributes (empty = no attributes)
- `expectedVariant` - Expected variant name
- `expectedValue` - Expected config value as JSON object

## Updating Test Data

To update test data after changes in sdk-tools:

```bash
cp /Users/nadiamayor/Projects/sdk-tools/sdk-configs/e2e-tests/*.json ./e2e/testdata/
cp /Users/nadiamayor/Projects/sdk-tools/sdk-configs/e2e-tests/*.csv ./e2e/testdata/
```

## Current Status

✅ **Tests are now running!** The e2e tests are functional with a **100% pass rate** (191/191 test cases passing).

### Recent Fixes

Fixed issues with config-to-definition conversion and evaluation:
- ✅ Resolved nil pointer panic by adding all matcher type conversions (BETWEEN_SEMVER, etc.)
- ✅ Fixed default treatment extraction from `config.Targeting.Default`
- ✅ Fixed traffic allocation defaulting to 100 when not specified
- ✅ Fixed condition type and combiner defaults (ROLLOUT, AND)
- ✅ Set KeySelector for all matchers (even those without attributes)
- ✅ **Added JSON type conversion** for attributes: float64 → int64, []interface{} → []string
- ✅ **Fixed empty matching key behavior** to return default treatment per spec
- ✅ **Default numeric matchers to NUMBER type** when type is null or unspecified
- ✅ **Fixed DATETIME matcher** timestamp conversion: milliseconds → seconds for attribute values
- ✅ **Fixed ALL_KEYS with attribute** by converting to MATCHES_STRING matcher that checks attribute existence

### Implementation Notes

**ALL_KEYS with attribute handling**: When an ALL_KEYS matcher has an `attribute` field specified, it should only match when that attribute exists (not match unconditionally). Since the go-split-commons `AllKeysMatcher` always returns `true` without checking attributes, we convert ALL_KEYS matchers with an attribute to `MATCHES_STRING` with pattern `.*` (match anything). This leverages the regex matcher's attribute existence check while maintaining the "match all values" behavior.

### Test Results

- **Evaluations test**: ✅ **191/191 passing (100%)** 
- **Traffic allocation test**: ✅ **234,937/234,937 passing (100%)** - Correct bucketing distribution
- **All unit tests**: ✅ PASSING - No race conditions detected

## Known Limitations

- **IN_LARGE_SEGMENT matcher**: Not supported in configs SDK. If present, would be treated as UNSUPPORTED_MATCHER
- **Large segments**: Configs SDK does not fetch or store large segments (large segment storage is nil, matching go-client behavior)
- **Prerequisites**: Not yet covered in test data
- **IN_SPLIT_TREATMENT matcher**: Not yet covered in test data
