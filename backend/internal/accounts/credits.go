package accounts

import (
	"codearts2api/internal/provider"
	"context"
	"encoding/json"
	"sync"
	"time"
)

const creditCacheTTL = 60 * time.Second

type creditCacheEntry struct {
	info *CreditInfo
	err  error
	at   time.Time
	seq  uint64
}

// CreditStore fences results against account replacement and invalidation.
// None of these methods performs I/O or runs under creditMu.
type CreditStore interface {
	BeginCreditRead(*Account) uint64
	PublishCredit(*Account, uint64, *CreditInfo, time.Time) bool
	CreditCurrent(string, uint64) bool
	InvalidateCredit(string)
}

// Credits owns only the original short query cache. It never updates inference
// account health or interprets native credentials.
type Credits struct {
	store       CreditStore
	creditMu    sync.Mutex
	creditCache map[string]creditCacheEntry
}

func NewCredits(store CreditStore) *Credits { return &Credits{store: store} }

type CreditOperations struct {
	Context  func(context.Context, *Account) context.Context
	Native   func(context.Context, *Account) (*CreditInfo, error)
	Provider func(context.Context, *Account) (provider.Adapter, json.RawMessage, error)
}

func (s *Credits) For(ctx context.Context, a *Account, fresh bool, ops CreditOperations) (*CreditInfo, error) {
	if ops.Context != nil {
		ctx = ops.Context(ctx, a)
	}
	if !fresh {
		if info, err, ok := s.Cached(a.ID); ok {
			return info, err
		}
	}
	var seq uint64
	if s.store != nil {
		seq = s.store.BeginCreditRead(a)
		if seq == 0 {
			return nil, ErrCredentialChanged
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var info *CreditInfo
	var err error
	if a.ProviderID() == provider.CodeArts {
		info, err = ops.Native(ctx, a)
	} else {
		adapter, raw, resolveErr := ops.Provider(ctx, a)
		if resolveErr != nil {
			return nil, resolveErr
		}
		var data json.RawMessage
		data, err = adapter.Credit(ctx, raw)
		if err == nil {
			info = &CreditInfo{}
			if err = json.Unmarshal(data, info); err != nil {
				return nil, err
			}
		}
	}
	at := time.Now()
	if s.store != nil {
		success := info
		if err != nil {
			success = nil
		}
		if !s.store.PublishCredit(a, seq, success, at) {
			return info, err
		}
	}
	s.put(a.ID, creditCacheEntry{info: info, err: err, at: at, seq: seq})
	return info, err
}

func (s *Credits) entry(id string) (creditCacheEntry, bool) {
	s.creditMu.Lock()
	e, ok := s.creditCache[id]
	s.creditMu.Unlock()
	if ok && e.seq != 0 && !s.store.CreditCurrent(id, e.seq) {
		return creditCacheEntry{}, false
	}
	return e, ok
}

func (s *Credits) Cached(id string) (*CreditInfo, error, bool) {
	e, ok := s.entry(id)
	if !ok || time.Since(e.at) > creditCacheTTL {
		return nil, nil, false
	}
	return e.info, e.err, true
}

// Snapshot projects the existing query cache even when stale. It never performs
// a quota query or refresh and never turns a missing observation into zero.
func (s *Credits) Snapshot(id string) (*CreditInfo, time.Time, bool, bool) {
	e, ok := s.entry(id)
	return e.info, e.at.UTC(), !e.at.IsZero() && time.Since(e.at) > creditCacheTTL, ok && e.err == nil && e.info != nil
}

func (s *Credits) Store(id string, info *CreditInfo, err error) {
	s.put(id, creditCacheEntry{info: info, err: err, at: time.Now()})
}

func (s *Credits) put(id string, e creditCacheEntry) {
	s.creditMu.Lock()
	defer s.creditMu.Unlock()
	if s.creditCache == nil {
		s.creditCache = map[string]creditCacheEntry{}
	}
	if e.seq == 0 || s.creditCache[id].seq < e.seq {
		s.creditCache[id] = e
	}
}

func (s *Credits) Invalidate(id string) {
	if s.store != nil {
		s.store.InvalidateCredit(id)
	}
	s.creditMu.Lock()
	delete(s.creditCache, id)
	s.creditMu.Unlock()
}

// Rows preserves the original four-account query concurrency and result order.
func (s *Credits) Rows(ctx context.Context, targets []*Account, fresh bool, ops CreditOperations) []map[string]any {
	results := make([]map[string]any, len(targets))
	var wg sync.WaitGroup
	// A fixed worker count bounds goroutines as well as upstream requests.
	for worker := 0; worker < min(4, len(targets)); worker++ {
		wg.Add(1)
		go func(offset int) {
			defer wg.Done()
			for i := offset; i < len(targets); i += 4 {
				a := targets[i]
				row := map[string]any{"id": a.ID, "name": a.DisplayName()}
				var info *CreditInfo
				err := ctx.Err()
				if err == nil {
					info, err = s.For(ctx, a, fresh, ops)
				}
				if err != nil {
					row["ok"] = false
					row["error"] = err.Error()
				} else {
					row["ok"] = true
					row["credit"] = info
				}
				results[i] = row
			}
		}(worker)
	}
	wg.Wait()
	return results
}
