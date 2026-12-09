package storage

// Model failures are independent of account credentials. A cooling model must
// not prevent the same account serving another model.
type ModelHealth struct {
	Failures       int    `json:"failures"`
	CooldownUntil  int64  `json:"cooldown_until"`
	UpdatedAt      int64  `json:"updated_at"`
	StreamCooldown bool   `json:"stream_cooldown,omitempty"`
	RateLimited    bool   `json:"rate_limited,omitempty"`
	LastError      string `json:"last_error,omitempty"`
}

func (s *Store) MarkModelResult(id, model string, ok bool, reason string, cooldown int) int64 {
	return s.markModelResult(id, model, ok, reason, cooldown, 0, false, false)
}

func (s *Store) MarkModelRateLimited(id, model, reason string, cooldown int) {
	s.markModelResult(id, model, false, reason, cooldown, 0, true, false)
}

func (s *Store) MarkModelStreamCooldown(id, model, reason string, cooldown int) int64 {
	return s.markModelResult(id, model, false, reason, cooldown, 0, false, true)
}

// MarkModelFailure applies the upstream deadline against the scheduling clock.
func (s *Store) MarkModelFailure(id, model, reason string, fallback int, retryAt int64, rateLimited bool) int64 {
	return s.markModelResult(id, model, false, reason, fallback, retryAt, rateLimited, false)
}

func (s *Store) markModelResult(id, model string, ok bool, reason string, cooldown int, retryAt int64, limited, stream bool) int64 {
	if model == "" {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	found := false
	for _, a := range s.st.Accounts {
		if a.ID == id {
			found = true
			break
		}
	}
	if !found {
		return 0
	}
	if s.st.ModelHealth == nil {
		s.st.ModelHealth = map[string]map[string]ModelHealth{}
	}
	if s.st.ModelHealth[id] == nil {
		s.st.ModelHealth[id] = map[string]ModelHealth{}
	}
	models := s.st.ModelHealth[id]
	if _, exists := models[model]; !exists && len(models) >= 256 {
		return 0
	}
	v := models[model]
	oldUntil := v.CooldownUntil
	v.UpdatedAt = s.poolNow().Unix()
	if ok {
		v.StreamCooldown = false
		v.RateLimited = false
		v.Failures = 0
		v.CooldownUntil = 0
		v.LastError = ""
	} else {
		// Overlapping cooldowns with different causes are not a pure rate limit.
		v.StreamCooldown = stream && (v.CooldownUntil <= v.UpdatedAt || v.StreamCooldown)
		v.RateLimited = limited && (v.CooldownUntil <= v.UpdatedAt || v.RateLimited)
		v.Failures++
		v.LastError = reason
		if retryAt > v.UpdatedAt {
			v.CooldownUntil = max(v.CooldownUntil, retryAt)
		} else if cooldown > 0 {
			v.CooldownUntil = max(v.CooldownUntil, v.UpdatedAt+int64(cooldown))
		}
	}
	models[model] = v
	if v.CooldownUntil > oldUntil {
		return v.CooldownUntil
	}
	return 0
}
func (s *Store) ModelHealthSnapshot() map[string]map[string]ModelHealth {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := map[string]map[string]ModelHealth{}
	for _, a := range s.st.Accounts {
		out[a.ID] = map[string]ModelHealth{}
		for k, v := range s.st.ModelHealth[a.ID] {
			out[a.ID][k] = v
		}
	}
	return out
}
func (s *Store) ClearModelHealth(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.st.ModelHealth, id)
}
