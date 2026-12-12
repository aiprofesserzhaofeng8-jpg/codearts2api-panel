package storage

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"codearts2api/internal/access"
	"codearts2api/internal/accounts"
)

// All counts scale together. Fixed-width IDs keep bytes/record stable.
func syntheticWriteStore(b *testing.B, scale int) *Store {
	b.Helper()
	s, err := Open(filepath.Join(b.TempDir(), "state.json"))
	if err != nil {
		b.Fatal(err)
	}
	group := AccountGroup{ID: "bench", Name: "bench", SearchServiceIDs: []string{"search"}}
	for i := range 12 * scale {
		id := fmt.Sprintf("acct-%05d", i)
		s.st.Accounts = append(s.st.Accounts, &accounts.Account{ID: id, Provider: "workbuddy", Scope: "cn", Enabled: true})
		group.AccountIDs = append(group.AccountIDs, id)
	}
	s.st.Groups = []AccountGroup{group}
	s.st.Keys = nil
	for i := range 8 * scale {
		id := fmt.Sprintf("u-%05d", i)
		s.st.Users = append(s.st.Users, access.User{ID: id, Username: id, Enabled: true, GroupID: group.ID, Revision: 1})
		for j := range 2 {
			s.st.Keys = append(s.st.Keys, &APIKey{Key: fmt.Sprintf("fixture-%05d-%d", i, j), Enabled: true, GroupID: group.ID, UserID: id})
		}
	}
	s.st.ExternalSearch = SearchCatalog{DefaultID: "search", Services: []SearchService{{ID: "search", Provider: "deepseek", Enabled: true, Quota: 10}}}
	for i := range 3200 * scale {
		row := LogEntry{RequestID: fmt.Sprintf("request-%09d", i), RequestKind: "inference", Protocol: "chat", Provider: "workbuddy", GroupID: group.ID, UserID: s.st.Users[i%len(s.st.Users)].ID, Account: group.AccountIDs[i%len(group.AccountIDs)], Model: "workbuddy/cn/fixture", Time: int64(1796000000 + i), Status: 200, Attempts: 1, LatencyMS: 148, Usage: TokenUsage{InputTokens: 120, OutputTokens: 45}}
		s.st.UsageRecords = append(s.st.UsageRecords, row)
		if i < 320*scale {
			s.st.Logs = append(s.st.Logs, row)
		}
	}
	// Commit the synthetic service catalog before timing its online journal.
	if err := s.Save(); err != nil {
		b.Fatal(err)
	}
	return s
}

func searchQuotaRoundTrip(s *Store) error {
	v, _, err := s.ReserveSearchAttempt("fixture-00000-0", "search", nil, false)
	if err != nil {
		return err
	}
	return s.CancelSearchAttempt(v, false)
}

// Use the same admission workload as BenchmarkStateWrite. Stage one successful
// WorkBuddy observation per account outside the timed region.
func BenchmarkCreditSnapshotWrite(b *testing.B) {
	for _, scale := range []int{1, 10, 100} {
		b.Run(fmt.Sprintf("%dx", scale), func(b *testing.B) {
			s := syntheticWriteStore(b, scale)
			for _, a := range s.st.Accounts {
				a.Incarnation = new(byte)
				info := &accounts.CreditInfo{Available: true, Total: 1000, Used: 700, Remaining: 300}
				if !s.PublishCredit(a, s.BeginCreditRead(a), info, time.Now()) || len(s.st.creditSnapshots[a.ID].raw) == 0 {
					b.Fatal("credit not staged")
				}
			}
			b.Run("MarshalIndent", func(b *testing.B) {
				b.ReportAllocs()
				var size int
				for b.Loop() {
					s.mu.Lock()
					raw, err := json.MarshalIndent(s.st, "", "  ")
					s.mu.Unlock()
					if err != nil {
						b.Fatal(err)
					}
					size = len(raw)
				}
				b.ReportMetric(float64(size), "bytes/state")
			})
			b.Run("AdmissionDuringWrites", func(b *testing.B) { benchmarkContendedAdmission(b, s) })
		})
	}
}

func BenchmarkStateWrite(b *testing.B) {
	for _, scale := range []int{1, 10, 100} {
		b.Run(fmt.Sprintf("%dx", scale), func(b *testing.B) {
			s := syntheticWriteStore(b, scale)
			for _, mode := range []string{"MarshalIndent", "Marshal"} {
				b.Run(mode, func(b *testing.B) {
					b.ReportAllocs()
					var size int
					for b.Loop() {
						s.mu.Lock()
						var raw []byte
						var err error
						if mode == "MarshalIndent" {
							raw, err = json.MarshalIndent(s.st, "", "  ")
						} else {
							raw, err = json.Marshal(s.st)
						}
						s.mu.Unlock()
						if err != nil {
							b.Fatal(err)
						}
						size = len(raw)
					}
					b.ReportMetric(float64(size), "bytes/state")
				})
			}
			b.Run("WriteState", func(b *testing.B) {
				raw, err := json.MarshalIndent(s.st, "", "  ")
				if err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				for b.Loop() {
					s.saveMu.Lock()
					err = s.writeState(raw)
					s.saveMu.Unlock()
					if err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("QuotaRoundTrip", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if err := searchQuotaRoundTrip(s); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("AdmissionDuringWrites", func(b *testing.B) { benchmarkContendedAdmission(b, s) })
		})
	}
}

func benchmarkContendedAdmission(b *testing.B, s *Store) {
	const readers = 4
	var ready, done sync.WaitGroup
	var samples [readers][]time.Duration
	stop := make(chan struct{})
	start := make(chan struct{})
	for i := range readers {
		ready.Add(1)
		done.Add(1)
		go func() {
			defer done.Done()
			ready.Done()
			<-start
			for {
				select {
				case <-stop:
					return
				default:
				}
				begin := time.Now()
				a, release, err := s.AcquireAccountForKey("", "workbuddy/cn/fixture", nil, "fixture-00000-0")
				elapsed := time.Since(begin)
				release()
				if err != nil || a == nil {
					b.Errorf("admission failed: %v", err)
					return
				}
				samples[i] = append(samples[i], elapsed)
				time.Sleep(time.Millisecond)
			}
		}()
	}
	ready.Wait()
	b.ResetTimer()
	close(start)
	var err error
	for range b.N {
		if err = searchQuotaRoundTrip(s); err != nil {
			break
		}
	}
	close(stop)
	done.Wait()
	b.StopTimer()
	if err != nil {
		b.Fatal(err)
	}
	var all []time.Duration
	for _, v := range samples {
		all = append(all, v...)
	}
	if len(all) == 0 {
		b.Fatal("no successful admission samples")
	}
	slices.Sort(all)
	for _, p := range []int{50, 99} {
		b.ReportMetric(float64(all[(p*len(all)+99)/100-1].Nanoseconds()), fmt.Sprintf("p%d-ns/admission", p))
	}
	b.ReportMetric(float64(len(all)), "admissions")
}
