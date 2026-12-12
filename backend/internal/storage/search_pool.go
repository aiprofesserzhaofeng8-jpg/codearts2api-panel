package storage

import (
	"codearts2api/internal/config"
	"math/rand/v2"
	"slices"
	"time"
)

// chooseSearchLocked selects only from the currently authorized group. Admin probes pin one service.
func (s *Store) chooseSearchLocked(key, requested string, excluded map[string]bool, probe bool) (SearchService, *config.EgressProxy, error) {
	var zero SearchService
	denied := config.ModelFailure(403, "search_not_allowed", "分组未获准使用此搜索服务")
	if s.journalErr != nil {
		return zero, nil, ErrUsagePersistence
	}
	var grants []string
	if !probe {
		found := false
		for _, k := range s.st.Keys {
			if k.Key != key {
				continue
			}
			if !k.Enabled {
				return zero, nil, config.ModelFailure(401, "invalid_key", "API 密钥已停用")
			}
			if err := s.keyOwnerLocked(k); err != nil {
				return zero, nil, denied
			}
			found = true
			for _, g := range s.st.Groups {
				if g.ID == k.GroupID {
					grants = g.SearchServiceIDs
					break
				}
			}
			break
		}
		if !found {
			return zero, nil, config.ModelFailure(401, "invalid_key", "API 密钥无效")
		}
	}
	id := requested
	if id == "" {
		id = s.st.ExternalSearch.DefaultID
	}
	auto := requested == "" && id == AutomaticSearch
	if id == "" {
		return zero, nil, config.ModelFailure(503, "search_default_missing", "未配置默认搜索服务")
	}
	if !probe && (len(grants) == 0 || !auto && !slices.Contains(grants, id)) {
		return zero, nil, denied
	}
	now := time.Now().UTC()
	bestWeight := -1.0
	bestCooling := true
	var chosen SearchService
	var outlet *config.EgressProxy
	for _, v := range s.st.ExternalSearch.Services {
		if (!auto && id != v.ID) || (!probe && !slices.Contains(grants, v.ID)) || excluded[v.ID] {
			continue
		}
		if !probe && !v.Enabled {
			if !auto {
				return zero, nil, config.ModelFailure(503, "search_disabled", "搜索服务已停用")
			}
			continue
		}
		if v.Expires > 0 && now.Unix() >= v.Expires {
			continue
		}
		var proxy *config.EgressProxy
		if v.ProxyID != "" {
			i := s.st.Egress.index(v.ProxyID)
			if i < 0 || now.Before(s.searchProxyCooldown[v.ProxyID]) {
				continue
			}
			p := s.st.Egress.Proxies[i]
			if !p.Enabled || p.Expired || p.ExpiresAt > 0 && p.ExpiresAt <= now.Unix() {
				continue
			}
			proxy = &p
		}
		weight := 0.0
		if v.Quota > 0 {
			left := v.Quota - v.UsageAt(now)
			if left <= 0 {
				continue
			}
			weight = float64(left) * (0.5 + rand.Float64())
		}
		// Rank ready services first, then by the original weight.
		cooling := auto && now.Before(s.searchServiceCooldown[v.ID])
		if bestCooling && !cooling || cooling == bestCooling && weight > bestWeight {
			bestCooling = cooling
			chosen, outlet, bestWeight = v, proxy, weight
		}
	}
	if chosen.ID == "" {
		return zero, nil, config.ModelFailure(503, "search_pool_unavailable", "没有可用的授权搜索服务")
	}
	return chosen, outlet, nil
}

func (v SearchService) UsageAt(now time.Time) int64 {
	if v.Month != now.UTC().Format("2006-01") {
		return 0
	}
	return v.Used
}

// A limited slot is saved before sending the query. A crash conservatively retains it.
func (s *Store) ReserveSearchAttempt(key, id string, excluded map[string]bool, probe bool) (SearchService, *config.EgressProxy, error) {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.searchJournalErr != nil {
		return SearchService{}, nil, ErrUsagePersistence
	}
	v, p, err := s.chooseSearchLocked(key, id, excluded, probe)
	if err != nil || v.Quota == 0 {
		return v, p, err
	}
	i := s.st.ExternalSearch.index(v.ID)
	old := v
	now := time.Now().UTC()
	v.Used = v.UsageAt(now) + 1
	v.Month = now.Format("2006-01")
	if err = s.commitSearchCount(i, old, v, "reserve"); err != nil {
		return SearchService{}, nil, ErrUsagePersistence
	}
	return v, p, nil
}

func (s *Store) CancelSearchAttempt(v SearchService, proxyFailed bool) error {
	return s.FailSearchAttempt(v, proxyFailed, 0)
}

func (s *Store) FailSearchAttempt(v SearchService, proxyFailed bool, cooldown time.Duration) error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.searchJournalErr != nil {
		return ErrUsagePersistence
	}
	if proxyFailed && v.ProxyID != "" {
		if s.searchProxyCooldown == nil {
			s.searchProxyCooldown = map[string]time.Time{}
		}
		s.searchProxyCooldown[v.ProxyID] = time.Now().Add(5 * time.Minute)
	}
	i := s.st.ExternalSearch.index(v.ID)
	if i >= 0 && cooldown > 0 && !proxyFailed {
		if s.searchServiceCooldown == nil {
			s.searchServiceCooldown = map[string]time.Time{}
		}
		s.searchServiceCooldown[v.ID] = time.Now().Add(cooldown)
	}
	if v.Quota == 0 || i < 0 {
		return nil
	}
	current := s.st.ExternalSearch.Services[i]
	if current.Month != v.Month || current.Used <= 0 {
		return nil
	}
	next := current
	next.Used--
	if err := s.commitSearchCount(i, current, next, "refund"); err != nil {
		return ErrUsagePersistence
	}
	return nil
}

func (s *Store) ClearSearchCooldown(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.searchServiceCooldown, id)
}
