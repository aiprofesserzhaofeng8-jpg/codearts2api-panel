package storage

import (
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"
)

// Limit the number of submissions per run with -benchtime=2048x. Use the same
// real filesystem, empty history and fixed worker counts for both versions.
func BenchmarkConcurrentUsageSettlement(b *testing.B) {
	for _, workers := range []int{1, 32, 128} {
		b.Run(fmt.Sprintf("workers_%d", workers), func(b *testing.B) {
			s, key := journalStore(b)
			if err := s.Save(); err != nil {
				b.Fatal(err)
			}
			times := make([]int64, b.N)
			var wg sync.WaitGroup
			start := make(chan struct{})
			for worker := range min(workers, b.N) {
				wg.Go(func() {
					entry := journalEntry("benchmark")
					<-start
					for i := worker; i < b.N; i += workers {
						at := time.Now()
						err := s.Record(entry, 2, key)
						times[i] = time.Since(at).Nanoseconds()
						if err != nil {
							b.Error(err)
							return
						}
					}
				})
			}
			b.ReportAllocs()
			b.ResetTimer()
			close(start)
			wg.Wait()
			b.StopTimer()
			if s.Stats().TotalRequests != int64(b.N) || s.Keys()[0].BudgetUsage.Requests != int64(b.N) {
				b.Fatal("incorrect settlement count")
			}
			slices.Sort(times)
			b.ReportMetric(float64(times[(b.N*95+99)/100-1]), "p95-ns")
			b.ReportMetric(float64(times[(b.N*99+99)/100-1]), "p99-ns")
		})
	}
}
