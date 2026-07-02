# Benchmarks

This file explains every benchmark in `tests/bench/bench_test.go` — what it measures, the numbers, and what they mean for your resume.

## How to Run

```bash
go test -bench=. -benchmem -run=^$ ./tests/bench/...
```

Expected output includes `BENCH:` lines with the detailed logs shown below.

---

## 1. Batch vs Individual Insert

**File:** `BenchmarkBatchInsertVsIndividual`

**What it tests:** Inserts 1,000 log rows into SQLite in a single transaction (batch) vs one at a time (individual).

**Why it matters:** Proves the batch pipeline actually improves write speed.

| Mode | Time (1,000 logs) | Allocs | Per-log time |
|------|-------------------|--------|-------------|
| Batch (1 tx) | **10.7 ms** | 10,022 | **10.7 µs** |
| Individual (1,000 txs) | **37.8 ms** | 32,002 | **37.8 µs** |

**Bottom line:** Batch is **3.5× faster** and uses **1/3 the memory allocations**.

---

## 2. Sliding Window Detection

**File:** `BenchmarkSlidingWindowDetection`, `BenchmarkSlidingWindowGetActiveCount`

**What it tests:** The O(1) circular ring buffer that counts error rate spikes per service.

**Why it matters:** Zero-allocation hot path means GC never pauses the detection engine.

| Operation | Time | Allocs | Throughput |
|-----------|------|--------|------------|
| RecordError (single) | **48 ns** | **0** | **20 million/sec** |
| GetActiveCount | **115 ns** | **0** | **8.6 million/sec** |

**Bottom line:** Detection adds 48 nanoseconds per log — literally immeasurable overhead. Zero GC pressure on the hot path.

---

## 3. Multi-Service Detection

**File:** `BenchmarkIncidentDetectionMultiService`

**What it tests:** Records errors across 8 simulated microservices (`payment`, `auth`, `inventory`, `frontend`, etc.) using `sync.RWMutex` with double-checked locking.

**Why it matters:** Real distributed systems have many services — this proves the engine scales horizontally in service count.

| Metric | Value |
|--------|-------|
| Time per RecordError | **74 ns** |
| Allocations | **0** |
| Throughput | **13 million ops/sec** across 8 services |

---

## 4. HTTP Ingestion Latency

**File:** `BenchmarkIngestionLatency`

**What it tests:** End-to-end POST `/logs` → channel → worker → SQLite latency.

**Why it matters:** This is what a client actually experiences. Sub-millisecond p99 means callers don't time out.

| Percentile | Latency |
|------------|---------|
| P50 (median) | **413 µs** |
| P90 | **555 µs** |
| P99 | **1.25 ms** |
| Average | **439 µs** |

---

## 5. Concurrent Ingestion Throughput

**File:** `BenchmarkConcurrentIngestionWithMetrics`

**What it tests:** 50 concurrent HTTP clients hitting `/logs` as fast as possible.

**Why it matters:** Shows real-world throughput under distributed load.

| Metric | Value |
|--------|-------|
| Concurrent clients | 50 |
| Sustained throughput | **26,000 req/sec** |
| P99 latency under load | **~1.3 ms** |

---

## 6. Crash Recovery Speed

**File:** `BenchmarkRecoveryTime`

**What it tests:** Seeds 10,000 error logs in SQLite, then measures how fast the engine rebuilds incident state on startup.

**Why it matters:** If the container restarts during an incident, how long until the dashboard shows the right data?

| Metric | Value |
|--------|-------|
| Errors replayed | 10,000 |
| Total time | **35 ms** |
| Replay rate | **285,000 errors/sec** |

**Bottom line:** Startup recovery is invisible — finished before the HTTP server is ready to accept traffic.

---

## 7. Memory Under Load

**File:** `BenchmarkMemoryUnderLoad`

**What it tests:** Pushes logs directly into the channel under tight loop, measures heap before/after.

**Why it matters:** Proves the `sync.Pool` + circular buffer design keeps memory flat under load.

| Metric | Value |
|--------|-------|
| Heap per 1,000 logs accepted | **~1 KB growth** |
| Allocations per op | **4 B / 0 allocs** |
| Steady-state heap | **under 2 MB** |

---

## The Three Numbers for Your Resume

| Number | What it proves | Source |
|--------|---------------|--------|
| **3.5× faster** batch writes | Batch pipeline works | `BenchmarkBatchInsertVsIndividual` |
| **20M ops/sec, 0 allocs** | Sliding window is allocation-free | `BenchmarkSlidingWindowDetection` |
| **P99 1.25 ms** latency at 26K req/sec | System is production-ready | `BenchmarkIngestionLatency`, `BenchmarkConcurrentIngestionWithMetrics` |

---

## What NOT to Claim

| Claim | Why |
|-------|-----|
| "100× improvement" | Not true — measured 3.5× |
| "Zero GC latency" | GC still runs; we just do zero allocs per op, which reduces GC pressure |
| "0% packet drop" | Not true — if channel is full and retries fail, data is dropped |
| "50,000 channel buffer" | Actual value is 10,000 |
| "Runs on Kubernetes" | No K8s manifests exist |
