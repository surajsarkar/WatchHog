# Testing WatchHog

This document outlines the testing philosophy, instructions, and specific edge-cases covered in the WatchHog test suite. If you are contributing PRs, your code must pass these tests, and any new features must include corresponding test coverage.

## Philosophy
WatchHog is a system daemon that runs with elevated privileges to access OS-level metrics (`/proc`). Because of this, our testing philosophy is deeply paranoid. We do not just test the "happy path." We actively test against:
- **Concurrency & Data Races**: The daemon is highly concurrent. Tests must ensure no map read/write panics exist.
- **Resource Exhaustion (DoS)**: Malformed configurations, massive strings, or zero-value bounds that could trigger infinite spin-loops or OOM crashes.
- **Silent Failures**: Network timeouts (SMTP/Slack) must gracefully recover without crashing the daemon.

## Running the Suite
We strictly enforce the Go Race Detector. You can run the entire suite locally via:

```bash
go test ./... -v -race
```

## Covered Scenarios & Attack Vectors

### 1. `internal/metrics` (OS Poller)
- **gopsutil Thread Safety**: We discovered that underlying `gopsutil` Process structs are not thread-safe. Our tests (`TestSecurity_ConcurrentGatherMetrics`) fire 50 concurrent goroutines to guarantee our global `sync.Mutex` correctly prevents data races.
- **Goroutine Leaks**: `TestStartProducer_ContextCancellation` ensures the background polling loop instantly shuts down on SIGTERM without leaking memory or blocking channels.

### 2. `internal/daemon` (API & Orchestrator)
- **Payload Bombs**: The local HTTP API (`POST /config`) is tested against 5MB garbage JSON arrays to ensure the JSON decoder safely rejects malformed payloads without panicking or allocating out of control (`TestSecurity_LargePayloadDoS`).
- **Concurrent API Abuse**: `TestSecurity_APIRaceConditions` pounds the API with concurrent `GET /metrics` requests while simultaneously hammering the `UpdateLatestSnapshot` writer to prove the `sync.RWMutex` locks are flawless.
- **Alert Storm Prevention**: The orchestrator is tested to ensure time-based cooldowns strictly drop redundant alerts so users don't get page-stormed (`TestOrchestrator_AlertCooldowns`).

### 3. `internal/notifications` (Slack, Email, Console)
- **Payload Fuzzing**: `TestSecurity_NotificationPayloadFuzzing` generates a 1.6MB malicious alert string and an array of 10,000 dummy processes to ensure string formatters and JSON marshallers don't OOM crash the daemon.
- **Network Blackholes**: The SMTP logic (`TestEmailNotifier_NetworkError`) forces a network failure against a dead port to prove the daemon gracefully logs TCP connection refusals rather than hanging indefinitely.

### 4. `internal/ui` (Bubble Tea Dashboard)
- **ANSI Injection**: The UI explicitly tests for control-character scrubbing so process names with malicious bash escape sequences cannot break the terminal layout or execute code (`TestDashboardModel_ANSIEscapes`).
- **OOB Panics**: Form interactions and list selections are tested against Out-Of-Bounds (OOB) array panics when no data is present.

### 5. `cmd/watchtower` (Entrypoint)
- **Configuration Sanitization**: If a user sets `poll_interval` or `top_k` to `0` or negative values, `loadConfig` aggressively overrides them back to safe bounds to prevent the daemon from immediately dropping into a 100% CPU spin-loop (`TestLoadConfig_ZeroValueSanitization`).
- **File Corruption Recovery**: If `~/.watchhog/config.json` is partially written or corrupted, the daemon falls back to safe defaults rather than panicking on boot.

## Writing Tests (Contributor Guide)

When submitting a Pull Request, your code must be accompanied by relevant tests. Follow these strict mechanics:

### 1. Assertions & Libraries
We **do not** use third-party assertion libraries like `testify`. We keep the dependency tree lean and rely exclusively on the standard library `testing` package.
- Use explicit `if err != nil { t.Fatalf("...") }` checks.
- Use table-driven tests (`[]struct`) for testing multiple inputs/outputs against a single function.

### 2. Mocking Strategy
- **Network Calls**: Never make live network requests in the test suite. Use the standard library `net/http/httptest` to spin up local mock servers (see `TestSlackNotifier` for an example of validating JSON payloads sent to a mock webhook).
- **Configuration & Dependencies**: Notice that plugins and sub-systems accept a `getConfig func() models.Config` instead of reading the file themselves. In tests, pass a closure that returns a hardcoded `models.Config` struct so you can deterministically simulate different user settings.

### 3. CI/CD Expectations
- All PRs are gated by automated GitHub Actions.
- Your code must compile cleanly and pass the `go test ./... -race` suite.
- If your PR introduces a new feature or endpoint, you must maintain the existing test coverage baseline. PRs that drop overall project coverage will be rejected.

## End-to-End Metrics Validation
Because WatchHog is heavily reliant on OS-level metrics, unit tests are not enough. We must ensure our metric calculation logic identically matches native Linux system tools (`free`, `top`, `/proc/stat`) and that the live process table is complete versus htop.

### Process list completeness
Every validator tick checks that every process htop would show (kernel threads hidden, userland threads hidden) is present in WatchHog's `/metrics` snapshot. A smoke test that starts its own daemon also lives in `e2e_tests/processlist`.

```bash
go test ./e2e_tests/processlist -v -count=1
```

To confirm the list stays complete for a period of time, run the validator against a live daemon:

```bash
go run ./e2e_tests/validator -duration 10m
```

Each tick prints `ProcessList=PASS|FAIL (htop=N watchhog=N missing=N)`. When the duration ends (or you hit Ctrl+C), the summary reports how many ticks matched. Exit code 0 means the process list held for the whole run.

### Running the E2E Validator
1. Start the WatchHog daemon: `go run ./cmd/wtop daemon`
2. Run the validator: `go run ./e2e_tests/validator -duration 10m`

The validator polls `/metrics` while simultaneously querying native system commands. It generates a continuous `discrepancy_report.csv`. If any metric variance exceeds our tolerance thresholds (e.g., ±3% CPU, ±500MB Memory), or if any htop process is missing from WatchHog, the script outputs a raw context dump to `discrepancy_dumps/` to help you perfectly trace the drift.

**Mandatory:** Any PR that modifies logic inside `internal/metrics/producer.go` must be accompanied by proof of a clean run of the E2E validator for at least 10 minutes.
