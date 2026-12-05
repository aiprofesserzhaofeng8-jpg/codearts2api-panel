package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/usage"
)

func historyFixture(i int, stamp int64) LogEntry {
	model := "workbuddy/cn/fixture"
	tokens := TokenUsage{Known: true, InputTokens: 500, OutputTokens: 80}
	currency := "USD"
	if i%2 == 0 {
		currency = "CNY"
	}
	price := ModelPrice{Currency: currency, Input: 1, Output: 4}
	cost := usage.EstimateCost(tokens, price)
	first := int64(20 + i%40)
	attempt := RequestAttempt{Number: 1, Account: "bench", Model: model, Status: 200, Usage: tokens, EstimatedCost: cost}
	details := []RequestAttempt{attempt}
	if i%4 == 0 {
		details[0].Status = 429
		attempt.Number = 2
		details = append(details, attempt)
	}
	return LogEntry{RequestID: fmt.Sprint(i), Time: stamp, GroupID: fmt.Sprint(i % 4), UserID: fmt.Sprint(i % 32), Provider: "workbuddy", Model: model, RequestKind: "inference", Protocol: "chat", Stream: true, Status: 200, Attempts: len(details), AttemptDetails: details, LatencyMS: 200 + first, FirstTokenMS: &first, Usage: tokens, EstimatedCost: cost}
}

func TestHistoryLoad(t *testing.T) {
	n, err := strconv.Atoi(os.Getenv("HISTORY_ROWS"))
	if err != nil {
		t.Skip("opt-in synthetic history load")
	}
	if n != 10000 && n != MaxUsageRecords {
		t.Fatal("expected 10000 or 100000 rows")
	}
	mixed := os.Getenv("HISTORY_MODE") == "mixed"
	s, err := Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.UpsertAccount(&accounts.Account{ID: "bench", Provider: "workbuddy", Scope: "cn", Enabled: true, MaxInFlight: 256})
	now := time.Now().Unix()
	s.st.UsageHistoryInitialized = true
	s.st.UsageRecords = make([]LogEntry, n)
	for i := range n {
		s.st.UsageRecords[i] = historyFixture(i, now-int64(n-i)*9)
	}
	save := func() (float64, error) {
		start := time.Now()
		err := s.Save()
		return float64(time.Since(start)) / float64(time.Millisecond), err
	}
	solo, err := save()
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	// Fixed arrivals avoid hiding long stalls behind a closed-loop generator.
	const requests = 300
	var admissions [requests]float64
	var wg sync.WaitGroup
	var saves []float64
	var queries []float64
	query := func() {
		start := time.Now()
		r := usage.PassiveHealth(s.UsageSnapshot(), usage.HealthQuery{From: now - 86400, To: time.Now().Unix()})
		if r.Final.Known == 0 {
			t.Error("empty fixture")
		}
		queries = append(queries, float64(time.Since(start))/float64(time.Millisecond))
	}
	start := time.Now()
	if mixed {
		wg.Go(func() {
			for i := range 3 {
				time.Sleep(time.Until(start.Add(time.Duration(i*2+1) * time.Second)))
				ms, err := save()
				if err != nil {
					t.Error(err)
					return
				}
				saves = append(saves, ms)
			}
		})
		wg.Go(func() {
			for i := range 24 {
				time.Sleep(time.Until(start.Add(time.Duration(i) * 250 * time.Millisecond)))
				query()
			}
		})
	}
	for i := range requests {
		time.Sleep(time.Until(start.Add(time.Duration(i) * 20 * time.Millisecond)))
		wg.Go(func() {
			entry := historyFixture(n+i, time.Now().Unix())
			began := time.Now()
			a, release, err := s.AcquireAccountForKey("", entry.Model, nil, "")
			admissions[i] = float64(time.Since(began)) / float64(time.Millisecond)
			if err != nil || a == nil {
				t.Error("admission failed", err)
				return
			}
			release()
			if err := s.Record(entry, 0); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if !mixed {
		for range 24 {
			query()
		}
	}
	slices.Sort(admissions[:])
	slices.Sort(queries)
	retained := len(s.UsageSnapshot())
	if retained != min(n+requests, MaxUsageRecords) {
		t.Fatal("unexpected retained count", retained)
	}
	t.Logf("rows=%d mixed=%t snapshot_bytes=%d snapshot_ms=%.2f mixed_saves_ms=%v admission_p95_ms=%.4f admission_max_ms=%.2f query_p95_ms=%.2f evicted=%d", n, mixed, info.Size(), solo, saves, admissions[(requests*95+99)/100-1], admissions[requests-1], queries[(len(queries)*95+99)/100-1], n+requests-retained)
}
