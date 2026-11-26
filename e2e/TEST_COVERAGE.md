# E2E Test Coverage Analysis

## Quick Start

```bash
# Run all e2e tests (~10 seconds)
go test ./e2e/... -race

# From project root (recommended)
go test ./... -count=1 -race
```

---

## Current Test Coverage

### ✅ Fully Covered

#### Evaluation Tests (`TestEvaluations`)
- **Status**: 191/191 passing (100%)
- **Coverage**:
  - All matcher types: WHITELIST, IN_SEGMENT, EQUAL_TO, GTE, LTE, BETWEEN
  - Numeric matchers with NUMBER and DATETIME types
  - Semver matchers: EQUAL_TO_SEMVER, GTE_SEMVER, LTE_SEMVER, BETWEEN_SEMVER, IN_LIST_SEMVER
  - Set matchers: EQUAL_TO_SET, CONTAINS_ANY_OF_SET, CONTAINS_ALL_OF_SET, PART_OF_SET
  - String matchers: STARTS_WITH, ENDS_WITH, CONTAINS_STRING, MATCHES_STRING
  - Boolean matcher: EQUAL_TO_BOOLEAN
  - ALL_KEYS matcher (with and without attributes)
  - UNSUPPORTED_MATCHER handling
  - Empty matching key (no target evaluation)
  - Bucketing key variations
  - Attribute type conversions (float64→int64, []interface{}→[]string)
  - Timestamp conversion for DATETIME matchers (ms→seconds)

#### Traffic Allocation Tests (`TestTrafficAllocation`)
- **Status**: 234,937/234,937 passing (100%)
- **Coverage**:
  - Traffic allocation bucketing across large key set
  - Correct distribution verification
  - Hash algorithm consistency

#### Sync Mode Tests (`TestSingleSync`, `TestSyncModeRegression` in `singlesync_test.go`)
- **Setup**: the mock backend counts requests per endpoint (`RequestCount`), can fail the next N `/configs` requests, and the fake SSE stream counts connections. Tests use the minimum polling rate (5s) and wait past it, so a polling loop that wrongly started would show up.
- **`singleSync` coverage**:
  - `fetches_once_and_never_syncs_again`: after the client is ready, the `/configs` and segment request counts don't change after waiting past the polling rate, no SSE connection is opened (push is granted by the mock, so streaming would connect if enabled), and evaluations serve the fetched config. "One fetch" means one sync at init, measured by comparing request counts, since commons can page `/configs` during that sync.
  - `still_reports_impressions_and_events`: evaluate and `Track`, then `Destroy()`; the mock receives the impressions and events (flushed on `Destroy()`).
  - `failed_first_fetch_is_retried`: the first `/configs` request returns 500. Evaluations return `control` until the retry succeeds, then use the fetched config, and nothing fetches again afterwards.
- **Regression coverage**:
  - `polling_keeps_polling`: `/configs` keeps being fetched and no SSE connection is opened.
  - `streaming_connects`, `empty_mode_acts_as_streaming` and `unknown_mode_acts_as_streaming`: each opens the SSE connection. The last one uses `"singlesync"` to show that matching is case-sensitive and an unknown value falls back to streaming.
- **Not covered**: a first fetch that fails forever (it makes `Destroy()` block while retries sleep, see the error scenarios below). The `RetryEnabled=false` case is covered by unit tests only.
#### AI Config Tests (`TestAiConfigs`, `TestAiConfigsUnmodeledSectionsStayReachable`)
- **Fixture**: `testdata/ai-configs.configs.json`. It is written by hand because sdk-tools has no AI config data yet.
- **Coverage**: for each config, the SDK serves the expected variant, `Value()` equals the variant exactly as served, and `LlmCallParserInstance` builds the expected `LlmCall`. The typed `client.GetAiConfig[T]` and untyped `cli.GetAiConfig` forms are checked against each other.
  - `ai_full` (the schema's own example): every section of the current schema — provider, model, effort, a `prompt` with a system prompt and three messages, `limits`, `model_parameters`, `tools` and `custom_properties`. Checks that the deprecated `UserPrompt` alias is the *latest* user message, that `MaxTokens` comes from `model_parameters` and never from `limits`, that a budget the schema allows but doesn't name reaches `Limits.Extra`, and that an uninterpreted `model_parameters` key is carried through.
  - `ai_minimal`: provider, model and `prompt.system` only. Every other field is unset, and the prompt carries no conversation.
  - `ai_sparse`: no provider and no prompt at all, since every field of the schema is optional. Only the model and effort bind. It has no `subtype` on the wire, so it checks that an AI config defaults to `llm_call`.
  - `ai_legacy`: the legacy schema of configs written before `prompt` and `model_parameters` existed (`system_prompt`, `user_prompt`, `temperature`, `top_p`, `max_tokens`), also with no `subtype`. Checks that its fields set their current-schema aliases, so `Prompt` and `ModelParameters` come back populated.
  - `ai_mixed`: both schemas at once, checking that each pair of aliases resolves on its own — the current schema wins, and the legacy values fill only what it omits, in `ModelParameters` as well as in the deprecated fields.
- **Guardrails**: the one section not exposed on `LlmCall`; a separate test checks that it, along with every other section, stays reachable unchanged through `Value()`.

### 🟡 Partially Covered

#### Client Lifecycle
- ✅ Client initialization
- ✅ BlockUntilReady
- ✅ IsReady status check
- ✅ Client destruction
- ❌ Timeout scenarios
- ❌ Retry behavior on network failures

#### Segments
- ✅ IN_SEGMENT matcher with populated segment (employees)
- ✅ IN_SEGMENT matcher with empty segment (developers)
- ❌ Segment updates (added/removed members)
- ❌ Segment synchronization failures

### ❌ Not Covered in E2E

Based on the README.md note: "Not covered yet: prerequisites and rule-based segment, in_large_segment and in_split_treatment matchers"

#### 1. Track Events
- ✅ **Concurrent track calls** - Tested in `concurrency_test.go` (2,500 concurrent track events)
- ✅ **Mixed operations** - Tested in `concurrency_test.go` (GetConfig + Track interleaved)
- 🟡 Event storage verification - Tested in unit tests only
- 🟡 Event flushing timing - Async nature makes it unreliable in e2e

**Coverage**: ✅ E2E tests in `concurrency_test.go`, Unit tests in `client_test.go`

#### 2. Impressions
- ✅ **OPTIMIZED vs DEBUG modes** - Tested in `impressions_test.go`
- ✅ **Impression data generation** - Tested with various target configurations
- ✅ **Concurrent impression generation** - 1,000 evaluations tested
- 🟡 Impression deduplication - Mode behavior tested, but not flush-level verification
- 🟡 Impression flush timing - Async nature makes precise timing tests unreliable in e2e

**Coverage**: ✅ E2E tests in `impressions_test.go`, Unit tests in `TestImpressionRecording`

#### 3. Advanced Features (Known Limitations)

These are documented as not supported or not yet covered:

##### a. Prerequisites
- **Status**: Not in test data
- **Impact**: High if feature is implemented
- **Action**: Wait for sdk-tools to add test data

##### b. Rule-Based Segments
- **Status**: Not in test data
- **Impact**: High if feature is implemented
- **Action**: Wait for sdk-tools to add test data

##### c. IN_LARGE_SEGMENT Matcher
- **Status**: Not supported by configs SDK (by design)
- **Impact**: Low - this is a feature gap, not a bug
- **Action**: None needed (documented limitation)

##### d. IN_SPLIT_TREATMENT Matcher (Dependencies)
- **Status**: Not in test data
- **Impact**: High if feature is implemented
- **Action**: Wait for sdk-tools to add test data

#### 4. Error Scenarios

##### Authentication
- ❌ Invalid API key handling - Not tested in e2e
- ❌ Expired token handling - Not tested in e2e
- ❌ Token refresh flow - Not tested in e2e

**Why not tested**: These scenarios trigger SDK retry behavior with long delays (10s, 20s, 30s) in background goroutines. The `Destroy()` method blocks waiting for retry goroutines to complete, causing tests to hang or take minutes to complete.

##### Network Failures
- ❌ Server timeouts - Not tested in e2e
- ❌ Connection failures - Not tested in e2e
- ❌ Retry behavior - Not tested in e2e
- ❌ Fallback configs - Not tested in e2e (though fallback mechanism exists and works in unit tests)
- ❌ Intermittent failures - Not tested in e2e

**Why not tested**: Similar to auth tests, network failure tests trigger SDK retry behavior that causes `Destroy()` to block indefinitely.

##### Malformed Data
- ❌ Invalid JSON responses - Not tested in e2e
- ❌ Missing required fields - Not tested in e2e
- ❌ Corrupted segment data - Not tested in e2e

**Why not tested**: Malformed data can trigger auth/network retries, leading to the same blocking behavior on `Destroy()`.

#### 5. Concurrency (`concurrency_test.go`) ✅
- ✅ **Multiple concurrent evaluations** - `TestConcurrentEvaluations` - 10,000 concurrent GetConfig calls
- ✅ **Race conditions under load** - `TestRaceConditions` - Tests shared key access, attribute maps
- ✅ **Thread-safety of client methods** - `TestConcurrentClientLifecycle` - Tests concurrent access during initialization

**Test Details**:

**TestConcurrentEvaluations** - Three subtests:
- `ConcurrentGetConfig`: 100 goroutines × 100 calls = 10,000 concurrent evaluations
- `ConcurrentTrack`: 50 goroutines × 50 calls = 2,500 concurrent track events
- `MixedConcurrentOperations`: 50 goroutines alternating GetConfig and Track

**TestConcurrentClientLifecycle** - Two subtests:
- `GetConfigDuringInitialization`: 10 goroutines calling GetConfig before client ready
- `IsReadyDuringOperations`: Concurrent IsReady checks while 1,000 evaluations running

**TestRaceConditions** - Two subtests:
- `SameKeyDifferentGoroutines`: 50 goroutines evaluating same key simultaneously
- `ReadWriteAttributes`: 20 goroutines with shared attribute maps (defensive copy pattern)

**Implementation Notes**:
- Race detector enabled in all tests (`go test -race`)
- Tests verify no panics, deadlocks, or race conditions
- Atomic counters track success/failure counts safely
- All 10,000+ operations complete successfully with no data races

**Coverage**: ✅ E2E tests in `concurrency_test.go` verify thread-safety under high concurrent load

#### 6. Configuration Options

##### Tested in E2E:
- ✅ **Impression modes** - OPTIMIZED and DEBUG tested in `impressions_test.go`

##### Not Tested in E2E:
- ❌ Different log levels
- ❌ Custom queue sizes beyond default
- ❌ Streaming vs polling mode
- ❌ Custom sync intervals

#### 7. SDK Initialization Variations

- ❌ SDK not ready (timeout scenarios) - Not tested in e2e
- ❌ SDK ready with partial data - Not tested in e2e
- ❌ SDK initialization failure recovery - Not tested in e2e

**Why not tested**: Initialization timeout and failure scenarios trigger SDK retry behavior with long delays, causing `Destroy()` to block.

**Unit test coverage**: ✅ Basic initialization covered in unit tests (`TestGetConfigSDKNotReady`)

## Test Suite Scope

### ✅ Covered in E2E Tests

1. **Core Evaluation** - `evaluations_test.go`
   - ✅ 191 evaluation test cases covering all matcher types
   - ✅ 234,937 traffic allocation test cases
   - **Status**: PASSING (100% pass rate)

2. **Concurrency** - `concurrency_test.go`
   - ✅ 10,000+ concurrent GetConfig calls
   - ✅ 2,500 concurrent Track calls
   - ✅ Mixed concurrent operations
   - ✅ Thread-safety and race conditions
   - **Status**: PASSING - No race conditions detected

3. **Impressions** - `impressions_test.go`
   - ✅ OPTIMIZED vs DEBUG impression modes
   - ✅ Impression data generation with various configurations
   - ✅ Concurrent impression generation (1,000 evaluations)
   - **Status**: PASSING - All modes work correctly

<<<<<<< HEAD
5. **Sync modes** - `singlesync_test.go`
   - ✅ `singleSync`: one sync at init, no streaming, no polling, reporting continues, failed first fetch retried
   - ✅ `polling`, `streaming`, empty and unknown modes unchanged
=======
4. **AI Configs** - `aiconfigs_test.go`
   - ✅ Both wire formats (schema-shaped and legacy flat), a sparse config, and the precedence of a config carrying both
   - ✅ Raw `Value()` and parsed `LlmCall`, through both the typed and untyped `GetAiConfig`
   - ✅ Unmodeled sections (`guardrails`, `limits`, `tools`, `custom_properties`) reachable through `Value()`
>>>>>>> development
   - **Status**: PASSING

### ❌ Not Covered in E2E Tests

**Error Scenario Tests** (removed due to SDK blocking behavior):
- Authentication failures (invalid API key, expired token, token refresh)
- Network failures (timeouts, connection errors, retries, fallbacks)
- Malformed data (invalid JSON, missing fields, corrupted segments)
- Initialization edge cases (timeouts, partial data, failure recovery)

**Why removed**: These scenarios trigger SDK retry behavior with exponential backoff (10s → 20s → 30s) in background goroutines. The `Destroy()` method blocks waiting for retry goroutines to complete their sleep cycles, causing tests to hang or take minutes. To ensure `go test ./... -count=1 -race` completes reliably in ~10 seconds, these tests were removed.

**Mitigation**: Core SDK retry/fallback mechanisms are covered in unit tests. E2E tests focus on functional correctness under normal operation.

### Future Enhancements (Wait for sdk-tools)

These features are not yet available in sdk-tools test data:

1. **Prerequisites Test** - Wait for test data from sdk-tools
2. **Rule-Based Segments Test** - Wait for test data from sdk-tools
3. **IN_SPLIT_TREATMENT Test** - Wait for test data from sdk-tools

### Not Applicable (By Design)

These features don't exist in the configs SDK or are intentionally not supported:

- **IN_LARGE_SEGMENT** - Configs SDK doesn't support large segments (documented limitation)
- **Large segments** - Not supported by configs SDK by design

## Summary

**Test Statistics**:
- Total test files: 8
- Total test functions: 20
- Core evaluation test cases: 191
- Traffic allocation test cases: 234,937
- Concurrent operations tested: 10,000+
- AI config scenarios: 5 (full, minimal, sparse, legacy, mixed)

**Current Coverage**: 
- ✅ **Excellent** - Config evaluation (100% of available test cases: 191/191)
- ✅ **Excellent** - Traffic allocation (100% of test cases: 234,937/234,937)
- ✅ **Excellent** - Concurrency (10,000+ concurrent operations, race detector enabled)
- ✅ **Excellent** - Impressions (OPTIMIZED and DEBUG modes)
- ✅ **Good** - AI configs (both schemas, received and parsed)
- ✅ **Good** - Unit tests for core functionality
- ❌ **Not Covered** - Error scenarios (auth, network, malformed data, initialization failures)

**Overall Assessment**: The SDK has strong e2e test coverage for functional correctness. Core evaluation (235k+ test cases), concurrency, and impression modes are thoroughly tested. Error handling scenarios are not covered in e2e tests due to SDK blocking behavior on `Destroy()`, but core retry/fallback mechanisms are covered in unit tests. The only remaining functional gaps are advanced features waiting for sdk-tools test data (prerequisites, rule-based segments, IN_SPLIT_TREATMENT matcher).

## Running Tests

```bash
# Run all e2e tests (~10 seconds)
go test ./e2e/... -race

# From project root (recommended)
go test ./... -count=1 -race
```

All tests complete in approximately 10 seconds.

**Specific test categories**:
```bash
# Core evaluation only
go test ./e2e -run TestEvaluations -v

# Traffic allocation only
go test ./e2e -run TestTrafficAllocation -v

# Concurrency tests
go test ./e2e -run TestConcurrent -v

# Impression tests
go test ./e2e -run TestImpression -v

# AI config tests
go test ./e2e -run TestAiConfigs -v
```
