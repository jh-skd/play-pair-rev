# Benchmark & Fail-Soft Verification Summary

## Test Environment & Methodology

- **OS**: macOS 27.0.1 (Build `26A434`, `darwin/arm64`)
- **CPU**: Apple M5 (10 logical cores)
- **Memory**: 24 GiB (`25769803776` bytes)
- **Go**: `go version go1.27.4 darwin/arm64`
- **Isolation**: 100% offline and deterministic, using in-memory repository/generator stubs and `httptest.NewRecorder()` through the real `api.New(...)` HTTP router, OpenAPI request schema validation, `sharedplan`, `planning`, `plan`, and `pow` implementations.
- **Benchmark Command**: `go test -run=^$ -bench=. -benchmem -count=5 ./internal/plan ./internal/sharedplan ./internal/pow ./internal/api`
- **Fail-Soft Latency Command**: `go test -v -count=1 -run "TestFailSoft" ./internal/api`
- **Race Verification**: `go test -race ./...` (0 failures, 0 data races)

---

## 1. Core Algorithm & PoW Microbenchmarks (`count=5`)

### 1.1 Plan Normalization & Structural Validation (`internal/plan`)

| Benchmark | Plan Size | Mean ns/op | Median ns/op | Min–Max ns/op | B/op | allocs/op |
|---|---|---:|---:|---:|---:|---:|
| `BenchmarkNormalize/Small_3d_8a` | 3 days, 8 activities | 13,957.6 | 13,976.0 | 13,837–14,028 | 2,104 | 23 |
| `BenchmarkNormalize/Medium_7d_25a` | 7 days, 25 activities | 14,831.8 | 14,815.0 | 14,700–14,989 | 2,408 | 27 |
| `BenchmarkNormalize/Large_21d_80a` | 21 days, 80 activities | 17,349.6 | 17,273.0 | 17,241–17,613 | 3,448 | 41 |
| `BenchmarkProblems/Small_3d_8a` | 3 days, 8 activities | 14,187.2 | 14,077.0 | 13,825–14,561 | 2,760 | 18 |
| `BenchmarkProblems/Medium_7d_25a` | 7 days, 25 activities | 16,258.6 | 15,779.0 | 15,243–19,150 | 4,616 | 22 |
| `BenchmarkProblems/Large_21d_80a` | 21 days, 80 activities | 20,538.2 | 20,575.0 | 20,270–20,781 | 11,728 | 41 |

### 1.2 JSON Pointer Diff & Constraint Validation (`internal/sharedplan`, `internal/plan`)

| Benchmark | Scope | Mean ns/op | Median ns/op | Min–Max ns/op | B/op | allocs/op |
|---|---|---:|---:|---:|---:|---:|
| `BenchmarkCompareDrafts/Small_3d_8a` | 3d, 8a JSON Pointer diff | 98,436.8 | 97,763.0 | 95,716–101,132 | 98,323 | 1,546 |
| `BenchmarkCompareDrafts/Medium_7d_25a` | 7d, 25a JSON Pointer diff | 203,731.0 | 203,501.0 | 202,231–205,862 | 237,900 | 3,221 |
| `BenchmarkCompareDrafts/Large_21d_80a` | 21d, 80a JSON Pointer diff | 569,076.0 | 568,689.0 | 568,145–571,371 | 752,795 | 8,698 |
| `BenchmarkValidateExistingConstraints/Small_3d_8a` | 1-way constraint guard | 269.1 | 267.0 | 264.1–274.4 | 0 | 0 |
| `BenchmarkValidateExistingConstraints/Medium_7d_25a` | 1-way constraint guard | 274.7 | 271.3 | 269.5–289.7 | 0 | 0 |
| `BenchmarkValidateExistingConstraints/Large_21d_80a` | 1-way constraint guard | 267.5 | 269.1 | 262.0–271.0 | 0 | 0 |
| `BenchmarkCheckMemberRequirements/Small_3d_8a_4req` | 4 active hard reqs | 178.0 | 177.5 | 174.2–182.4 | 0 | 0 |
| `BenchmarkCheckMemberRequirements/Medium_7d_25a_12req` | 12 active hard reqs | 403.5 | 403.0 | 394.9–416.9 | 0 | 0 |
| `BenchmarkCheckMemberRequirements/Large_21d_80a_30req` | 30 active hard reqs | 918.3 | 909.4 | 887.5–950.1 | 0 | 0 |

### 1.3 Proof-of-Work SHA-256 Verification & Bounded Solve (`internal/pow`)

| Benchmark | Difficulty | Mean ns/op | Median ns/op | Mean hashes/op | B/op | allocs/op |
|---|---|---:|---:|---:|---:|---:|
| `BenchmarkPoWVerify/8bits` | 8-bit | 50.2 | 50.0 | 1 | 0 | 0 |
| `BenchmarkPoWVerify/12bits` | 12-bit | 50.7 | 50.3 | 1 | 0 | 0 |
| `BenchmarkPoWVerify/14bits` | 14-bit | 50.4 | 50.0 | 1 | 0 | 0 |
| `BenchmarkPoWVerify/16bits` | 16-bit | 49.9 | 50.0 | 1 | 0 | 0 |
| `BenchmarkPoWSolve/8bits` | 8-bit | 7,540.0 | 7,550.0 | 146.5 | 8 | 1 |
| `BenchmarkPoWSolve/12bits` | 12-bit | 250,328.6 | 250,054.0 | 4,727.2 | 8 | 1 |
| `BenchmarkPoWSolve/14bits` | 14-bit | 955,870.6 | 946,565.0 | 17,826.8 | 8 | 1 |
| `BenchmarkPoWSolve/16bits` | 16-bit | 3,909,401.8 | 3,907,595.0 | 74,005.8 | 8 | 1 |

---

## 2. Fail-Soft Overload Boundaries & Concurrent Revision Contention (`internal/api`)

### 2.1 Overload Protection Guards

| Boundary | Test Scenario | Observed Outcomes | Reject Benchmark (Mean ns/op, B/op, allocs/op) |
|---|---|---|---|
| **8-Slot AI Concurrency Semaphore** (`planning.Service`) | 20 concurrent `POST /trips/:id/messages` with gated slow generator | Max concurrent = **8**; **8** HTTP 200 (cleanly advance rev 1->3); **12** fail-soft HTTP 429 (`rate_limited`, untouched rev 1); post-release request succeeds (HTTP 200) | `BenchmarkAISemaphoreReject`: **2,934.0 ns/op**, 8,602 B/op, 46 allocs/op |
| **10 req/min Source IP Rate Limit** (`authLimiter`) | 20 sequential `POST /sessions` from `198.51.100.42` | First **10** HTTP 201 (`Login` called 10x); remaining **10** fail-soft HTTP 429 (`rate_limited`, `Retry-After: 60`); distinct IP succeeds (HTTP 201) | `BenchmarkAuthRateLimitReject`: **2,009.2 ns/op**, 7,250 B/op, 31 allocs/op |
| **>1 MiB JSON Payload Guard** (`http.MaxBytesReader` `1<<20`) | 1.2 MiB (`1,258,291` B title) `PUT /trips/trip/shared-plan` | Immediate HTTP **413** (`request_too_large`); revision stays 1; subsequent normal `PUT` succeeds (HTTP 200, rev -> 2) | `BenchmarkPayloadGuardReject1200KB`: **707,517.6 ns/op**, 4,207,863 B/op, 85 allocs/op |

### 2.2 Concurrent Shared-Plan Optimistic Revision Writes (`PUT /trips/:id/shared-plan`)

Across **20 independent contention rounds** per concurrency level (`N = 10, 20, 50`) against the same base revision:

| Concurrency `N` | Total Reqs (20 rounds) | HTTP 200 OK | HTTP 409 Conflict | Silent Overwrites | P50 (ms) | P95 (ms) | P99 (ms) | Round Bench Mean ns/op | Round B/op | Round allocs/op |
|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| **10** | 200 | 20 (1/round) | 180 (9/round) | **0** | 0.117 | 0.575 | 0.662 | 234,639.4 | 323,480 | 3,031 |
| **20** | 400 | 20 (1/round) | 380 (19/round) | **0** | 0.080 | 0.344 | 0.646 | 467,126.0 | 642,202 | 6,070 |
| **50** | 1,000 | 20 (1/round) | 980 (49/round) | **0** | 0.202 | 0.727 | 1.039 | 1,046,360.0 | 1,568,130 | 14,937 |

---

## 3. Evidence & Source Files

- Benchmark & fail-soft suites:
  - `internal/plan/plan_bench_test.go`
  - `internal/sharedplan/compare_bench_test.go`
  - `internal/pow/pow_bench_test.go`
  - `internal/api/failsoft_bench_test.go`
- Evidence artifacts (`docs/report-v4/evidence/benchmarks/`):
  - `benchmark-raw.txt`
  - `benchmark-metrics.csv`
  - `benchmark-summary.md`
  - `fig-6-perf-latency.pdf` / `fig-6-perf-latency.png`
  - `fig-6-failsoft-concurrency.pdf` / `fig-6-failsoft-concurrency.png`
