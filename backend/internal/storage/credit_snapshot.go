package storage

import (
	"bytes"
	"encoding/json"
	"regexp"
	"time"

	"codearts2api/internal/accounts"
)

// raw is an immutable, bounded projection. The two sequence numbers are
// process-local: a refresh does not evict the previous live cache while running.
type creditSnapshot struct {
	started, published uint64
	at                 time.Time
	raw                json.RawMessage
}

func (v creditSnapshot) live(now time.Time) bool {
	return len(v.raw) > 0 && !v.at.After(now) && now.Sub(v.at) <= 24*time.Hour
}

func (s *State) setCredit(id string, v creditSnapshot) {
	if s.creditSnapshots == nil {
		s.creditSnapshots = make(map[string]creditSnapshot)
	}
	s.creditSnapshots[id] = v
}

func (s *Store) BeginCreditRead(a *accounts.Account) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, current := range s.st.Accounts {
		if current.ID == a.ID && current.Incarnation == a.Incarnation &&
			current.ProviderID() == a.ProviderID() && current.Scope == a.Scope {
			s.creditSequence++
			v := s.st.creditSnapshots[a.ID]
			v.started = s.creditSequence
			s.st.setCredit(a.ID, v)
			return v.started
		}
	}
	return 0
}

// PublishCredit stages a successful observation for the next ordinary save.
// Replacement, deletion and invalidation remove the ticket under the same lock.
func (s *Store) PublishCredit(a *accounts.Account, seq uint64, info *accounts.CreditInfo, at time.Time) bool {
	var raw json.RawMessage
	if info != nil && info.Available {
		raw = projectCredit(a, info, at.UTC())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.st.creditSnapshots[a.ID]
	if seq == 0 || v.started != seq || v.published == seq {
		return false
	}
	v.published = seq
	if raw != nil {
		v.at, v.raw = at, raw
	}
	s.st.setCredit(a.ID, v)
	return true
}

func (s *Store) CreditCurrent(id string, seq uint64) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return seq != 0 && s.st.creditSnapshots[id].published == seq
}

// StartupCredit is a display-only copy for the admin account page. A published
// observation (including a cached error) permanently supersedes the restart
// candidate. Invalidation and account replacement remove the slot altogether.
func (s *Store) StartupCredit(id string) (*CreditMetrics, time.Time) {
	s.mu.RLock()
	v := s.st.creditSnapshots[id]
	s.mu.RUnlock()
	if v.published != 0 || !v.live(time.Now()) {
		return nil, time.Time{}
	}
	// raw is immutable and was validated on load. Decode outside the state lock.
	var r creditRecord
	if json.Unmarshal(v.raw, &r) != nil {
		return nil, time.Time{}
	}
	return &r.Credit, v.at.UTC()
}

func (s *Store) InvalidateCredit(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.st.creditSnapshots, id)
}

func (s *Store) clearCreditLocked(id string) func() {
	v, ok := s.st.creditSnapshots[id]
	delete(s.st.creditSnapshots, id)
	return func() {
		if ok {
			s.st.creditSnapshots[id] = v
		}
	}
}

const maxCreditBytes = 8 << 10

type creditRecord struct {
	Format    int           `json:"format"`
	AccountID string        `json:"account_id"`
	Provider  string        `json:"provider"`
	Scope     string        `json:"scope"`
	Observed  time.Time     `json:"observed_at"`
	Credit    CreditMetrics `json:"credit"`
}

// CreditMetrics excludes upstream URLs, free text and non-optional
// numeric fields whose zero values are not meaningful for window-based plans.
type CreditMetrics struct {
	Available bool                     `json:"available"`
	Kind      string                   `json:"kind,omitempty"`
	Unit      string                   `json:"unit,omitempty"`
	Updated   int64                    `json:"updated_at,omitempty"`
	Windows   []creditWindow           `json:"windows,omitempty"`
	Balance   *accounts.QuotaBalance   `json:"balance,omitempty"`
	Total     *float64                 `json:"total,omitempty"`
	Used      *float64                 `json:"used,omitempty"`
	Remaining *float64                 `json:"remaining,omitempty"`
	Expiring  float64                  `json:"expiring,omitempty"`
	Basic     *accounts.CreditCategory `json:"basic,omitempty"`
	OnDemand  *accounts.CreditCategory `json:"on_demand,omitempty"`
	Bonus     *accounts.CreditCategory `json:"bonus,omitempty"`
	ResetDate string                   `json:"reset_date,omitempty"`
}

type creditWindow struct {
	ID            string   `json:"id"`
	Name          string   `json:"name,omitempty"` // Only populated on the HTTP copy.
	Unit          string   `json:"unit,omitempty"`
	Used          *float64 `json:"used,omitempty"`
	Total         *float64 `json:"total,omitempty"`
	Remaining     *float64 `json:"remaining,omitempty"`
	Utilization   *float64 `json:"utilization,omitempty"`
	ResetsAt      int64    `json:"resets_at,omitempty"`
	ExpiresAt     int64    `json:"expires_at,omitempty"`
	WindowSeconds int64    `json:"window_seconds,omitempty"`
	Unlimited     bool     `json:"unlimited,omitempty"`
}

var (
	creditWindowID = regexp.MustCompile(`^(balance|balance-(CNY|USD)|total|plan|trial|bonus[_-][0-9]{1,2}|userQuota|addOnQuota|orgResourcePackage|five_hour|seven_day(_sonnet|_opus|_overage_included|_oauth_apps)?|(codex|additional_[0-9]{1,2})_(primary|secondary)_window|weekly|monthly|quota-[0-9]{1,2})$`)
	creditDecimal  = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)
)

func creditUnit(unit string) bool {
	switch unit {
	case "", "credits", "percent", "USD", "CNY":
		return true
	}
	return false
}

func validResetDate(date string) bool {
	if date == "" {
		return true
	}
	for _, layout := range []string{time.DateOnly, time.DateTime, "2006-01-02 15:04", time.RFC3339} {
		if _, err := time.Parse(layout, date); err == nil {
			return true
		}
	}
	return false
}

func projectCredit(a *accounts.Account, info *accounts.CreditInfo, at time.Time) json.RawMessage {
	m := CreditMetrics{Available: true, Kind: info.Kind, Unit: info.Unit, Updated: info.UpdatedAt,
		Balance: info.Balance}
	for _, w := range info.Windows {
		m.Windows = append(m.Windows, creditWindow{ID: w.ID, Unit: w.Unit, Total: w.Total, Used: w.Used,
			Remaining: w.Remaining, Utilization: w.Utilization, ResetsAt: w.ResetsAt, ExpiresAt: w.ExpiresAt,
			WindowSeconds: w.WindowSeconds, Unlimited: w.Unlimited})
	}
	if len(m.Windows) == 0 && m.Balance == nil {
		m.Total, m.Used, m.Remaining = &info.Total, &info.Used, &info.Remaining
		m.Expiring, m.Basic, m.OnDemand, m.Bonus = info.Expiring, info.Basic, info.OnDemand, info.Bonus
		if validResetDate(info.ResetDate) {
			m.ResetDate = info.ResetDate
		}
	}
	r := creditRecord{1, a.ID, a.ProviderID(), a.Scope, at, m}
	return r.encode()
}

func (r creditRecord) encode() json.RawMessage {
	m := r.Credit
	if !m.Available || !creditUnit(m.Unit) || m.Updated < 0 || !validResetDate(m.ResetDate) ||
		(m.Kind != "" && m.Kind != "credits" && m.Kind != "windows") {
		return nil
	}
	if len(m.Windows) == 0 && m.Balance == nil {
		switch r.Provider {
		case "codearts", "workbuddy", "trae", "raccoon":
		default:
			return nil
		}
		if m.Remaining == nil || m.Total == nil || m.Used == nil || *m.Remaining < 0 || *m.Total < 0 || *m.Used < 0 || m.Expiring < 0 {
			return nil
		}
	} else if m.Total != nil || m.Used != nil || m.Remaining != nil {
		return nil
	}
	for _, w := range m.Windows {
		if !creditWindowID.MatchString(w.ID) || w.Name != "" || !creditUnit(w.Unit) ||
			w.ResetsAt < 0 || w.ExpiresAt < 0 || w.WindowSeconds < 0 ||
			(!w.Unlimited && w.Remaining == nil && w.Utilization == nil && w.Used == nil && w.Total == nil) {
			return nil
		}
		for _, n := range []*float64{w.Total, w.Used, w.Remaining, w.Utilization} {
			if n != nil && *n < 0 {
				return nil
			}
		}
	}
	if b := m.Balance; b != nil {
		if !creditUnit(b.Unit) || (!b.Unlimited && b.Amount == nil) ||
			(b.Amount != nil && (len(*b.Amount) > 80 || !creditDecimal.MatchString(*b.Amount))) {
			return nil
		}
	}
	raw, err := json.Marshal(r)
	if err != nil || len(raw) > maxCreditBytes {
		return nil
	}
	return raw
}

func (s *State) loadCredit(a *accountJSON) {
	if len(a.Credit) == 0 {
		return
	}
	// Indented snapshots can be larger than the compact on-disk allowance.
	var compact bytes.Buffer
	if json.Compact(&compact, a.Credit) != nil || compact.Len() > maxCreditBytes {
		return
	}
	var r creditRecord
	decoder := json.NewDecoder(&compact)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&r) != nil || r.Format != 1 || r.AccountID != a.ID || r.Provider != a.ProviderID() || r.Scope != a.Scope {
		return
	}
	v := creditSnapshot{at: r.Observed, raw: r.encode()}
	if v.live(time.Now()) {
		s.setCredit(a.ID, v)
	}
}
