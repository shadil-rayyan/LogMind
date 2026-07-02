package bench_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"logmind/internal/api"
	"logmind/internal/config"
	"logmind/internal/detection"
	"logmind/internal/domain"
	"logmind/internal/ingestion"
	"logmind/internal/storage"
)

func setupBenchEnv(b *testing.B, cfg *config.Config) (*httptest.Server, func()) {
	if cfg == nil {
		cfg = &config.Config{
			Port:             "8080",
			DBPath:           ":memory:",
			MaxWorkerPool:    4,
			LogChannelBuffer: 10000,
			SlidingWindowSec: 60,
			ErrorThreshold:   3,
			BatchSize:        1000,
			BatchTimeout:     50 * time.Millisecond,
		}
	}

	db, err := storage.InitDB(cfg.DBPath)
	if err != nil {
		b.Fatalf("failed to init db: %v", err)
	}

	repo := storage.NewSQLiteLogRepository(db)
	engine := detection.NewEngine(cfg.SlidingWindowSec)
	logChannel := make(chan domain.Log, cfg.LogChannelBuffer)
	logHandler := ingestion.NewLogHandler(logChannel)

	workerPool := ingestion.NewWorkerPool(cfg, repo, engine, logChannel)
	workerPool.Start()

	mux := api.NewRouter(cfg, logHandler, engine)
	ts := httptest.NewServer(mux)

	cleanup := func() {
		close(logChannel)
		workerPool.Wait()
		db.Close()
		ts.Close()
	}

	return ts, cleanup
}

func makeLogPayload(service, level, message string) []byte {
	payload := domain.Log{Service: service, Level: level, Message: message}
	body, _ := json.Marshal(payload)
	return body
}

func BenchmarkIngestionThroughput(b *testing.B) {
	ts, cleanup := setupBenchEnv(b, nil)
	defer cleanup()

	payload := makeLogPayload("bench-service", "info", "benchmark log entry")

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		client := &http.Client{Timeout: 2 * time.Second}
		for pb.Next() {
			resp, err := client.Post(ts.URL+"/logs", "application/json", bytes.NewReader(payload))
			if err != nil {
				continue
			}
			resp.Body.Close()
		}
	})
}

func BenchmarkIngestionLatency(b *testing.B) {
	ts, cleanup := setupBenchEnv(b, nil)
	defer cleanup()

	payload := makeLogPayload("bench-service", "info", "benchmark log entry")
	client := &http.Client{Timeout: 2 * time.Second}

	var latencies []time.Duration

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		start := time.Now()
		resp, err := client.Post(ts.URL+"/logs", "application/json", bytes.NewReader(payload))
		elapsed := time.Since(start)
		if err != nil {
			continue
		}
		resp.Body.Close()
		latencies = append(latencies, elapsed)
	}
	b.StopTimer()

	if len(latencies) == 0 {
		b.Fatal("no successful requests")
	}

	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })

	var total time.Duration
	for _, l := range latencies {
		total += l
	}
	avg := total / time.Duration(len(latencies))
	p50 := latencies[len(latencies)*50/100]
	p90 := latencies[len(latencies)*90/100]
	p99 := latencies[len(latencies)*99/100]

	b.Logf("--- Ingestion Latency (N=%d) ---", len(latencies))
	b.Logf("Avg: %v | P50: %v | P90: %v | P99: %v", avg, p50, p90, p99)
}

func BenchmarkSlidingWindowDetection(b *testing.B) {
	sm := domain.NewServiceMetrics(60)
	now := time.Now().Unix()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sm.RecordError(now + int64(i%60))
	}
	b.StopTimer()

	b.Logf("--- Sliding Window Detection (N=%d) ---", b.N)
	b.Logf("RecordError: %d ops in %.2f sec", b.N, b.Elapsed().Seconds())
	b.Logf("Throughput: %.0f ops/sec", float64(b.N)/b.Elapsed().Seconds())
}

func BenchmarkSlidingWindowGetActiveCount(b *testing.B) {
	sm := domain.NewServiceMetrics(60)
	now := time.Now().Unix()

	for i := 0; i < 10000; i++ {
		sm.RecordError(now + int64(i%60))
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sm.GetActiveCount(now)
	}
}

func BenchmarkBatchInsertVsIndividual(b *testing.B) {
	db, err := storage.InitDB(":memory:")
	if err != nil {
		b.Fatalf("failed to init db: %v", err)
	}
	defer db.Close()

	repo := storage.NewSQLiteLogRepository(db)
	ctx := context.Background()

	logs := make([]domain.Log, 1000)
	now := time.Now().Unix()
	for i := range logs {
		logs[i] = domain.Log{
			Service:   fmt.Sprintf("svc-%d", i%10),
			Level:     "error",
			Message:   "benchmark error",
			Timestamp: now + int64(i),
		}
	}

	b.Run("BatchInsert_1000", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if err := repo.InsertBatch(ctx, logs); err != nil {
				b.Fatalf("batch insert failed: %v", err)
			}
		}
	})

	b.Run("IndividualInsert_1000", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			for _, l := range logs {
				if err := repo.InsertBatch(ctx, []domain.Log{l}); err != nil {
					b.Fatalf("individual insert failed: %v", err)
				}
			}
		}
	})
}

func BenchmarkMemoryUnderLoad(b *testing.B) {
	cfg := &config.Config{
		Port:             "8080",
		DBPath:           ":memory:",
		MaxWorkerPool:    4,
		LogChannelBuffer: 10000,
		SlidingWindowSec: 60,
		ErrorThreshold:   3,
		BatchSize:        1000,
		BatchTimeout:     50 * time.Millisecond,
	}

	db, err := storage.InitDB(cfg.DBPath)
	if err != nil {
		b.Fatalf("failed to init db: %v", err)
	}

	repo := storage.NewSQLiteLogRepository(db)
	engine := detection.NewEngine(cfg.SlidingWindowSec)
	logChannel := make(chan domain.Log, cfg.LogChannelBuffer)

	workerPool := ingestion.NewWorkerPool(cfg, repo, engine, logChannel)
	workerPool.Start()

	var memBefore runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&memBefore)

	totalSent := int64(0)
	totalAccepted := int64(0)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		select {
		case logChannel <- domain.Log{
			Service:   "mem-bench",
			Level:     "error",
			Message:   "memory benchmark log entry",
			Timestamp: time.Now().Unix(),
		}:
			atomic.AddInt64(&totalAccepted, 1)
		default:
		}
		atomic.AddInt64(&totalSent, 1)
	}

	close(logChannel)
	workerPool.Wait()
	b.StopTimer()

	var memAfter runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&memAfter)

	heapGrowth := int64(memAfter.HeapAlloc) - int64(memBefore.HeapAlloc)
	gcCyclesAfter := memAfter.NumGC

	b.Logf("--- Memory Under Load ---")
	b.Logf("Messages sent: %d | Accepted: %d", totalSent, totalAccepted)
	b.Logf("Heap before: %d KB | Heap after: %d KB", memBefore.HeapAlloc/1024, memAfter.HeapAlloc/1024)
	b.Logf("Heap growth per 1K accepted: %.2f KB", float64(heapGrowth)/1024/(float64(totalAccepted)/1000))
	b.Logf("GC cycles total: %d", gcCyclesAfter)
	b.Logf("Goroutines: %d", runtime.NumGoroutine())
}

func BenchmarkConcurrentIngestionWithMetrics(b *testing.B) {
	ts, cleanup := setupBenchEnv(b, nil)
	defer cleanup()

	concurrency := 50
	payload := makeLogPayload("bench-service", "info", "benchmark log entry")

	var successCount int64
	var failCount int64
	var latenciesMu sync.Mutex
	var allLatencies []time.Duration

	b.ResetTimer()

	var wg sync.WaitGroup
	requestsPerWorker := b.N / concurrency
	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			client := &http.Client{Timeout: 2 * time.Second}
			localLats := make([]time.Duration, 0, requestsPerWorker)
			for i := 0; i < requestsPerWorker; i++ {
				start := time.Now()
				resp, err := client.Post(ts.URL+"/logs", "application/json", bytes.NewReader(payload))
				elapsed := time.Since(start)
				if err != nil || resp.StatusCode != http.StatusAccepted {
					atomic.AddInt64(&failCount, 1)
					if resp != nil {
						resp.Body.Close()
					}
					continue
				}
				resp.Body.Close()
				atomic.AddInt64(&successCount, 1)
				localLats = append(localLats, elapsed)
			}
			latenciesMu.Lock()
			allLatencies = append(allLatencies, localLats...)
			latenciesMu.Unlock()
		}()
	}
	wg.Wait()
	b.StopTimer()

	totalDuration := b.Elapsed().Seconds()
	throughput := float64(successCount) / totalDuration

	sort.Slice(allLatencies, func(i, j int) bool { return allLatencies[i] < allLatencies[j] })

	var avg time.Duration
	for _, l := range allLatencies {
		avg += l
	}
	if len(allLatencies) > 0 {
		avg /= time.Duration(len(allLatencies))
	}

	p99Idx := int(math.Ceil(float64(len(allLatencies)) * 0.99))
	var p99 time.Duration
	if p99Idx > 0 && p99Idx <= len(allLatencies) {
		p99 = allLatencies[p99Idx-1]
	}

	b.Logf("--- Concurrent Ingestion (workers=%d, N=%d) ---", concurrency, b.N)
	b.Logf("Success: %d | Failed: %d | Duration: %.2fs", successCount, failCount, totalDuration)
	b.Logf("Throughput: %.0f req/sec", throughput)
	b.Logf("Latency Avg: %v | P99: %v", avg, p99)
	b.Logf("Goroutines: %d", runtime.NumGoroutine())
}

func BenchmarkIncidentDetectionMultiService(b *testing.B) {
	engine := detection.NewEngine(60)
	services := []string{"payment", "auth", "inventory", "frontend", "cart", "search", "notifications", "shipping"}
	now := time.Now().Unix()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		svc := services[i%len(services)]
		engine.RecordError(svc, now+int64(i%60))
	}
	b.StopTimer()

	b.Logf("--- Multi-Service Detection (services=%d, N=%d) ---", len(services), b.N)
	b.Logf("RecordError: %.0f ops/sec", float64(b.N)/b.Elapsed().Seconds())

	metricMap := engine.GetMetricMap()
	b.Logf("Services tracked: %d", len(metricMap))
}

func BenchmarkRecoveryTime(b *testing.B) {
	db, err := storage.InitDB(":memory:")
	if err != nil {
		b.Fatalf("failed to init db: %v", err)
	}
	defer db.Close()

	repo := storage.NewSQLiteLogRepository(db)
	ctx := context.Background()

	now := time.Now().Unix()
	totalLogs := 10000

	logs := make([]domain.Log, totalLogs)
	for i := range logs {
		logs[i] = domain.Log{
			Service:   fmt.Sprintf("svc-%d", i%20),
			Level:     "error",
			Message:   "recovery benchmark error",
			Timestamp: now - int64(i%60),
		}
	}

	singleBatchSize := 1000
	for i := 0; i < totalLogs; i += singleBatchSize {
		end := i + singleBatchSize
		if end > totalLogs {
			end = totalLogs
		}
		if err := repo.InsertBatch(ctx, logs[i:end]); err != nil {
			b.Fatalf("seed failed: %v", err)
		}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		engine := detection.NewEngine(60)
		recent, err := repo.RecentErrors(ctx, now-60)
		if err != nil {
			b.Fatalf("recent errors query failed: %v", err)
		}
		engine.Replay(recent)
	}
	b.StopTimer()

	b.Logf("--- Startup Recovery Benchmark (seeded=%d errors) ---", totalLogs)
	b.Logf("Recovery time: %v per iteration (avg over %d runs)", b.Elapsed()/time.Duration(b.N), b.N)
	b.Logf("Throughput: %.0f errors/sec replay rate", float64(totalLogs)/(b.Elapsed().Seconds()/float64(b.N)))
}
