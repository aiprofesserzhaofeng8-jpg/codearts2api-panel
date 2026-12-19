package server

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/storage"
)

// These scenarios open hundreds of loopback sockets and exercise real fsync.
// Do not run them as part of ordinary go test or CI.
func TestGatewayLoad(t *testing.T) {
	if os.Getenv("P17_LOAD") != "1" {
		t.Skip("set P17_LOAD=1 to run isolated gateway pressure tests")
	}
	t.Run("Ladder", func(t *testing.T) {
		for _, n := range []int{10, 50, 100, 200, 500} {
			t.Run(strconv.Itoa(n), func(t *testing.T) {
				g := newLoadRig(t, 16, 32, 10, loadReply{first: 150 * time.Millisecond, interval: 50 * time.Millisecond, parts: 8, text: "piece"})
				for _, stream := range []bool{false, true} {
					g.all.peak.Store(0)
					start := time.Now()
					var results []loadSample
					for range 3 {
						wave := loadWave(n, func(i int) loadSample {
							return g.request(t.Context(), g.keys[i%len(g.keys)], stream, 0)
						})
						results = append(results, wave...)
					}
					t.Logf("ladder n=%d stream=%t peak=%d", n, stream, g.all.peak.Load())
					reportLoad(t, results, time.Since(start))
				}
				g.checkTotals(t, int64(6*n))
				g.checkRoutes(t, int64(6*n), 32)
			})
		}
	})
	t.Run("Long", func(t *testing.T) {
		g := newLoadRig(t, 4, 8, 8, loadReply{first: time.Second, interval: 250 * time.Millisecond, parts: 117, text: "piece"})
		start := time.Now()
		results := loadWave(32, func(i int) loadSample {
			return g.request(t.Context(), g.keys[i%8], true, 0)
		})
		reportLoad(t, results, time.Since(start))
		g.checkTotals(t, 32)
		g.checkRoutes(t, 32, 8)
	})
	t.Run("SlowReader", func(t *testing.T) {
		// 4 MiB per consumer. Delay reading each event for two clients only.
		g := newLoadRig(t, 2, 8, 4, loadReply{interval: 5 * time.Millisecond, parts: 256, text: strings.Repeat("x", 16<<10)})
		start := time.Now()
		results := loadWave(10, func(i int) loadSample {
			pause := time.Duration(0)
			if i < 2 {
				pause = 25 * time.Millisecond
			}
			return g.request(t.Context(), g.keys[i%4], true, pause)
		})
		checkLoad(t, results, 200)
		t.Logf("slow reader peak=%d slow_ms=%d,%d fast_p95_ms=%.2f wave=%v", g.all.peak.Load(), results[0].elapsed.Milliseconds(), results[1].elapsed.Milliseconds(), loadPercentile(loadDurations(results[2:]), 95), time.Since(start))
		g.checkTotals(t, 10)
		g.checkRoutes(t, 10, 8)
	})
	t.Run("Soak", testLoadSoak)
}

func loadDurations(results []loadSample) []time.Duration {
	times := make([]time.Duration, len(results))
	for i, x := range results {
		times[i] = x.elapsed
	}
	return times
}

func reportLoad(t *testing.T, results []loadSample, elapsed time.Duration) {
	t.Helper()
	checkLoad(t, results, 200)
	var first, done, tail []time.Duration
	for _, x := range results {
		if x.first > 0 {
			first = append(first, x.first)
			done = append(done, x.done)
			// streamChat flushes [DONE] before recording usage. Measure the
			// remaining HTTP time per request, not a difference of percentiles.
			tail = append(tail, x.elapsed-x.done)
		}
	}
	times := loadDurations(results)
	t.Logf("ok=%d rps=%.2f p50_ms=%.2f p95_ms=%.2f p99_ms=%.2f sse=%d first_p95_ms=%.2f done_p95_ms=%.2f tail_p95_ms=%.2f",
		len(times), float64(len(times))/elapsed.Seconds(), loadPercentile(times, 50), loadPercentile(times, 95), loadPercentile(times, 99),
		len(first), loadPercentile(first, 95), loadPercentile(done, 95), loadPercentile(tail, 95))
}

func (g *loadRig) checkRoutes(t *testing.T, expected, limit int64) {
	t.Helper()
	low, high, peak := expected, int64(0), int64(0)
	for _, m := range g.sources {
		low = min(low, m.calls.Load())
		high = max(high, m.calls.Load())
		peak = max(peak, m.peak.Load())
	}
	t.Logf("upstream peak=%d per-source peak=%d calls_range=%d..%d", g.all.peak.Load(), peak, low, high)
	// Small waves can keep reusing a subset of sources via sticky sessions.
	if g.all.calls.Load() != expected || peak > limit {
		t.Fatalf("unexpected upstream distribution: calls=%d want=%d limit=%d", g.all.calls.Load(), expected, limit)
	}
}

func testLoadSoak(t *testing.T) {
	duration := 5 * time.Minute
	if raw := os.Getenv("P17_SOAK"); raw != "" {
		v, err := time.ParseDuration(raw)
		if err != nil || v < 30*time.Second {
			t.Fatal("P17_SOAK must be a duration >= 30s")
		}
		duration = v
	}
	g := newLoadRig(t, 8, 8, 8, loadReply{first: 200 * time.Millisecond, interval: 150 * time.Millisecond, parts: 8, text: "piece"})
	const workers = 32
	results := make(chan loadSample, workers)
	var wg sync.WaitGroup
	start := time.Now()
	for i := range workers {
		wg.Go(func() {
			for seq := i; time.Since(start) < duration; seq++ {
				select {
				case results <- g.request(t.Context(), g.keys[i%len(g.keys)], seq%2 == 0, 0):
				case <-t.Context().Done():
					return
				}
			}
		})
	}
	go func() { wg.Wait(); close(results) }()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	var count int64
	var window []loadSample
	last := start
	for {
		select {
		case x, ok := <-results:
			if !ok {
				if len(window) > 0 {
					reportLoad(t, window, time.Since(last))
				}
				g.checkTotals(t, count)
				g.checkRoutes(t, count, 8)
				t.Logf("soak count=%d elapsed=%v", count, time.Since(start))
				// No final Save: opening the snapshot must replay the uncheckpointed tail once.
				g.panel.Close()
				reopened, err := storage.Open(g.s.Store.Path())
				if err != nil {
					t.Fatal(err)
				}
				if after := reopened.Stats(); after.UsageRequests != count || after.InputTokens != 5*count || after.OutputTokens != 2*count {
					t.Fatalf("settlement changed after reopen: %+v", after)
				}
				return
			}
			count++
			window = append(window, x)
		case <-ticker.C:
			now := time.Now()
			reportLoad(t, window, now.Sub(last))
			last = now
			window = window[:0]
			// Same cadence as app.Start; the workers remain active during Save.
			if err := g.s.Store.Save(); err != nil {
				t.Fatal(err)
			}
			saved := time.Since(now)
			info, err := os.Stat(g.s.Store.Path())
			if err != nil {
				t.Fatal(err)
			}
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			t.Logf("at=%ds completed=%d goroutines=%d heap_MiB=%.1f GC=%d state_MiB=%.1f save_ms=%.1f",
				int(now.Sub(start).Seconds()), count, runtime.NumGoroutine(), float64(m.HeapAlloc)/(1<<20), m.NumGC, float64(info.Size())/(1<<20), float64(saved)/float64(time.Millisecond))
		}
	}
}

// Measure a successful local retry-driver pass without network or settlement.
// Only the selected account needs a credential snapshot.
func BenchmarkAccountRetryAdmission(b *testing.B) {
	for _, n := range []int{16, 128} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			st, err := openTestState(b, filepath.Join(b.TempDir(), "state.json"))
			if err != nil {
				b.Fatal(err)
			}
			for i := range n {
				st.UpsertAccount(&accounts.Account{ID: strconv.Itoa(i), Provider: "workbuddy", Scope: "cn", Enabled: true, Credentials: []byte(`{"fixture":true}`)})
			}
			s := newConfiguredServer(st)
			ctx := withRoutingModel(b.Context(), "workbuddy/cn/fixture")
			success := func(context.Context, *accounts.Account) error { return nil }
			b.ReportAllocs()
			for b.Loop() {
				if a, err := s.withAccountRetry(ctx, time.Minute, success); err != nil || a == nil {
					b.Fatal("admission failed", err)
				}
			}
		})
	}
}
