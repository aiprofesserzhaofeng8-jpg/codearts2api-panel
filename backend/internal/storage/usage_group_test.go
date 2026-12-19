package storage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"codearts2api/internal/access"
)

var errUsageDisk = errors.New("injected usage disk failure")

// Only the journal writer accesses the probe, under journalMu. The actual
// writes and syncs use production file handles in the test's private directory.
type usageProbe struct {
	fault     string
	opens     int
	batches   []int
	afterSync func()
}

type probedUsageFile struct {
	usageAppendFile
	probe  *usageProbe
	writes int
}

func (p *usageProbe) open(path string) (usageAppendFile, error) {
	p.opens++
	if p.fault == "open" {
		return nil, errUsageDisk
	}
	f, err := openUsageAppendFile(path)
	if err != nil {
		return nil, err
	}
	return &probedUsageFile{usageAppendFile: f, probe: p}, nil
}

func (f *probedUsageFile) Write(b []byte) (int, error) {
	f.writes++
	if f.writes == 2 {
		switch f.probe.fault {
		case "short":
			return f.usageAppendFile.Write(b[:len(b)/2])
		case "write":
			return 0, errUsageDisk
		}
	}
	return f.usageAppendFile.Write(b)
}

func (f *probedUsageFile) Sync() error {
	if err := f.usageAppendFile.Sync(); err != nil {
		return err
	}
	p := f.probe
	p.batches = append(p.batches, f.writes)
	if p.afterSync != nil {
		p.afterSync()
	}
	if p.fault == "sync" {
		return errUsageDisk
	}
	return nil
}

// Hold the existing writer lock until all Record calls have joined in a known
// order. No sleeps or assumptions about how quickly the filesystem responds.
func queueUsage(t *testing.T, s *Store, count int, record func(int) error) <-chan error {
	t.Helper()
	s.journalMu.Lock()
	defer s.journalMu.Unlock()
	return joinPendingUsage(t, s, count, record)
}

// Called while the journal is held by the test or by a blocked sync.
func joinPendingUsage(t *testing.T, s *Store, count int, record func(int) error) <-chan error {
	t.Helper()
	results := make(chan error, count)
	deadline := time.Now().Add(5 * time.Second)
	for i := range count {
		go func() { results <- record(i) }()
		for {
			s.mu.RLock()
			joined := s.pendingUsage != nil && len(s.pendingUsage.rows) == i%maxUsageGroup+1
			s.mu.RUnlock()
			if joined {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("submission %d did not join the pending group", i)
			}
			runtime.Gosched()
		}
	}
	return results
}

func awaitUsage(t *testing.T, results <-chan error, count int, want error) {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for i := range count {
		select {
		case err := <-results:
			if !errors.Is(err, want) {
				t.Fatalf("result %d: got %v, want %v", i, err, want)
			}
		case <-timeout:
			t.Fatalf("only %d/%d callers returned", i, count)
		}
	}
}

// Restart on the exact bytes at a crash point. Replaying the copy must not
// checkpoint the live fixture or interfere with the writer still under test.
func restartUsageCopy(t *testing.T, s *Store) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state.json")
	for _, suffix := range []string{"", ".search.jsonl", ".usage.jsonl"} {
		raw, err := os.ReadFile(s.Path() + suffix)
		if suffix == ".usage.jsonl" && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path+suffix, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	recovered, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return recovered
}

func TestUsageGroupSyncAndWalletReplay(t *testing.T) {
	s, user, first := userFixture(t, KeyBudget{MaxRequests: 2})
	second, err := s.AddUserKeyAndSave(user.ID, "second")
	if err != nil {
		t.Fatal(err)
	}
	enableTestWallet(t, s, user, "10")
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	keys := []string{first.Key, second.Key}
	entries := []LogEntry{journalEntry("one"), journalEntry("two")}
	release := make([]func(), len(keys))
	for i, key := range keys {
		release[i], _, err = s.BeginRequestBudget(key)
		if err != nil {
			t.Fatal(err)
		}
		if err = s.ReserveConsumerQuote(key, entries[i].RequestID, "journal-model", 0, nil); err != nil {
			t.Fatal(err)
		}
		entries[i].Usage = TokenUsage{Known: true, OutputTokens: int64(i+1) * 500000}
	}
	entries[0].UserID = user.ID // second owner resolved from the key
	entries[1].UsageIncomplete = true
	held := s.UserReservedCredits(user.ID)
	synced, resume := make(chan struct{}, 1), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(resume) })
	defer unblock()
	probe := &usageProbe{afterSync: func() { synced <- struct{}{}; <-resume }}
	s.usageOpen = probe.open
	results := queueUsage(t, s, 2, func(i int) error {
		defer release[i]()
		return s.Record(entries[i], 2, keys[i])
	})
	select {
	case <-synced:
	case <-time.After(5 * time.Second):
		t.Fatal("file did not sync")
	}
	select {
	case result := <-results:
		t.Fatal("Record returned before sync confirmation", result)
	default:
	}
	if held == 0 || s.UserReservedCredits(user.ID) != held || s.Users()[0].InFlight != 2 || s.Stats().TotalRequests != 0 {
		t.Fatal("published settlement or released budget during sync")
	}
	if _, err := s.BeginKeyBudget(first.Key); err == nil {
		t.Fatal("another request bypassed the shared reservations")
	}
	// Crash after sync but before publication must recover both charges.
	crashed := restartUsageCopy(t, s)
	unblock()
	awaitUsage(t, results, 2, nil)
	if probe.opens != 1 || !slices.Equal(probe.batches, []int{2}) {
		t.Fatal("expected one two-line sync", probe)
	}
	for _, store := range []*Store{s, crashed, reopenJournal(t, crashed)} {
		assertSettlementEqual(t, s, store)
		got, _ := store.User(user.ID)
		if got.Wallet.Balance != 7*access.CreditScale || !got.Wallet.ReviewRequired || got.BudgetUsage.Requests != 2 ||
			store.UserReservedCredits(user.ID) != 0 || store.Users()[0].InFlight != 0 {
			t.Fatal("wrong wallet or shared budget after group", got.Wallet, got.BudgetUsage)
		}
		ledger := store.UserLedger(user.ID)
		if len(ledger) != 3 || ledger[0].ID != "usage:2" || ledger[0].Reference != "two" ||
			ledger[1].ID != "usage:1" || ledger[1].Reference != "one" || ledger[1].Balance != 9*access.CreditScale {
			t.Fatal("wallet entries out of order or charged twice", ledger)
		}
		for _, k := range store.Keys() {
			if k.BudgetUsage.Requests != 1 {
				t.Fatal("wrong per-key usage", k.BudgetUsage)
			}
		}
	}
}

func TestUsageGroupBoundedFIFO(t *testing.T) {
	s, key := journalStore(t)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	probe := &usageProbe{}
	s.usageOpen = probe.open
	const count = 2*maxUsageGroup + 1
	results := queueUsage(t, s, count, func(i int) error {
		return s.Record(journalEntry(fmt.Sprint(i)), 2, key)
	})
	awaitUsage(t, results, count, nil)
	if probe.opens != 3 || !slices.Equal(probe.batches, []int{maxUsageGroup, maxUsageGroup, 1}) {
		t.Fatal("unexpected group sizes", probe)
	}
	raw, err := os.ReadFile(s.usageJournalPath())
	if err != nil || bytes.Contains(raw, []byte(key)) || !bytes.HasSuffix(raw, []byte{'\n'}) {
		t.Fatal("invalid journal or leaked key", err)
	}
	lines := bytes.Split(bytes.TrimSuffix(raw, []byte{'\n'}), []byte{'\n'})
	if len(lines) != count {
		t.Fatal("wrong number of journal lines", len(lines))
	}
	for i, line := range lines {
		var r usageJournalRecord
		if json.Unmarshal(line, &r) != nil || r.Sequence != uint64(i+1) || r.Entry.RequestID != fmt.Sprint(i) || r.KeyHash != usageKeyHash(key) {
			t.Fatalf("unexpected journal row %d", i)
		}
	}
	assertSettlementEqual(t, s, reopenJournal(t, s))
}

func TestUsageGroupCheckpointDuringSync(t *testing.T) {
	s, key := journalStore(t)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	synced, resume := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(resume) })
	defer unblock()
	probe := &usageProbe{afterSync: sync.OnceFunc(func() {
		close(synced)
		<-resume
	})}
	s.usageOpen = probe.open
	first := queueUsage(t, s, 3, func(i int) error {
		return s.Record(journalEntry(fmt.Sprintf("first-%d", i)), 2, key)
	})
	select {
	case <-synced:
	case <-time.After(5 * time.Second):
		t.Fatal("first sync not reached")
	}

	// Save cannot sample the new offset with the old in-memory sequence.
	saved := make(chan error, 1)
	go func() { saved <- s.Save() }()
	deadline := time.Now().Add(5 * time.Second)
	for s.saveMu.TryLock() {
		s.saveMu.Unlock()
		if time.Now().After(deadline) {
			t.Fatal("Save did not start")
		}
		runtime.Gosched()
	}
	next := joinPendingUsage(t, s, 2, func(i int) error {
		return s.Record(journalEntry(fmt.Sprintf("next-%d", i)), 2, key)
	})
	unblock()
	awaitUsage(t, first, 3, nil)
	awaitUsage(t, next, 2, nil)
	awaitUsage(t, saved, 1, nil)
	if !slices.Equal(probe.batches, []int{3, 2}) {
		t.Fatal("late callers joined a sealed group", probe.batches)
	}
	// The second group may be in the checkpoint or in the retained suffix.
	// Neither group may straddle the boundary or be applied twice.
	raw, err := os.ReadFile(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	var snap State
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	tail, err := os.ReadFile(s.usageJournalPath())
	if err != nil {
		t.Fatal(err)
	}
	if (snap.UsageSequence != 3 && snap.UsageSequence != 5) ||
		int(snap.UsageSequence)+bytes.Count(tail, []byte{'\n'}) != 5 {
		t.Fatal("checkpoint split a group or lost a suffix", snap.UsageSequence)
	}
	assertSettlementEqual(t, s, reopenJournal(t, s))
}

func TestUsageGroupWriteFailures(t *testing.T) {
	for _, tc := range []struct {
		fault string
		want  error
		disk  int64
	}{
		{"open", errUsageDisk, 0},
		{"write", errUsageDisk, 1},
		{"short", io.ErrShortWrite, 1},
		{"sync", errUsageDisk, 3},
	} {
		t.Run(tc.fault, func(t *testing.T) {
			s, key := journalStore(t)
			if err := s.Save(); err != nil {
				t.Fatal(err)
			}
			probe := &usageProbe{fault: tc.fault}
			s.usageOpen = probe.open
			results := queueUsage(t, s, 3, func(i int) error {
				return s.Record(journalEntry(fmt.Sprint(i)), 2, key)
			})
			awaitUsage(t, results, 3, tc.want)
			if s.Stats().TotalRequests != 3 || s.Keys()[0].BudgetUsage.Tokens != 48 {
				t.Fatal("failed group lost real consumption")
			}
			if _, err := s.BeginKeyBudget(key); !errors.Is(err, ErrUsagePersistence) {
				t.Fatal("inference not stopped", err)
			}
			if _, _, err := s.BeginExternalSearch(key, ""); !errors.Is(err, ErrUsagePersistence) {
				t.Fatal("search not stopped", err)
			}
			if err := s.Record(journalEntry("already-in-flight"), 2, key); !errors.Is(err, tc.want) || probe.opens != 1 {
				t.Fatal("in-flight request retried an uncertain append", err)
			}
			recovered := restartUsageCopy(t, s)
			if recovered.Stats().TotalRequests != tc.disk || recovered.Keys()[0].BudgetUsage.Requests != tc.disk {
				t.Fatal("unexpected durable prefix", recovered.Stats().TotalRequests)
			}
			s.usageOpen = nil
			if err := s.Save(); err != nil {
				t.Fatal(err)
			}
			release, err := s.BeginKeyBudget(key)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			if err := s.Record(journalEntry("after-save"), 2, key); err != nil {
				t.Fatal(err)
			}
			if s.Stats().TotalRequests != 5 || s.st.UsageSequence != 5 || s.Keys()[0].BudgetUsage.Requests != 5 {
				t.Fatal("checkpoint lost or duplicated failed settlements")
			}
			assertSettlementEqual(t, s, reopenJournal(t, s))
		})
	}
}
