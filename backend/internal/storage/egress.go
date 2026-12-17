package storage

import (
	"codearts2api/internal/accounts"
	"codearts2api/internal/codearts"
	"codearts2api/internal/config"
	"codearts2api/internal/provider"
	"fmt"
	"slices"
	"time"
)

type ProxyCatalog struct {
	Revision uint64               `json:"revision"`
	Proxies  []config.EgressProxy `json:"proxies,omitempty"`
}

func (st *State) hydrateProxies() error {
	if st.Egress.Revision == 0 && len(st.Egress.Proxies) == 0 {
		st.Egress.Revision = 1
	}
	if !config.ValidModelRevision(st.Egress.Revision) {
		return fmt.Errorf("无效的代理目录版本")
	}
	entries := map[string]*config.EgressProxy{}
	for i := range st.Egress.Proxies {
		p := &st.Egress.Proxies[i]
		if err := p.Validate(); err != nil {
			return err
		}
		if p.ID == "" || entries[p.ID] != nil || !config.ValidModelRevision(p.Revision) {
			return fmt.Errorf("无效的代理记录")
		}
		entries[p.ID] = p
	}
	for _, a := range st.Accounts {
		if a == nil {
			continue
		}
		a.Egress = entries[a.ProxyID]
		if a.ProxyID != "" && a.Egress == nil {
			return fmt.Errorf("账号绑定的代理不存在")
		}
	}
	return nil
}

type ProxyAccount struct {
	Direct   bool   `json:"direct,omitempty"`
	Platform string `json:"platform"`
	Notes    string `json:"notes,omitempty"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	ProxyID  string `json:"proxy_id"`
}

func (s *Store) ProxySnapshot() (ProxyCatalog, []ProxyAccount) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c := s.st.Egress
	c.Proxies = slices.Clone(c.Proxies)
	rows := make([]ProxyAccount, 0, len(s.st.Accounts))
	for _, a := range s.st.Accounts {
		rows = append(rows, ProxyAccount{Direct: a.ProxyID == "" && a.ProxyFallbackOrigin != "", ID: a.ID, Name: a.DisplayName(), ProxyID: a.ProxyID, Platform: a.ProviderID(), Notes: a.Note})
	}
	return c, rows
}

func (s *Store) mutateProxies(rev uint64, change func(*ProxyCatalog, []*accounts.Account) error) error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	old, accts := s.st.Egress, s.st.Accounts
	if err := checkRevision(rev, old.Revision); err != nil {
		return err
	}
	next := old
	next.Proxies = slices.Clone(old.Proxies)
	rows := cloneAccounts(accts)
	var err error
	next.Revision, err = bumpRevision(old.Revision)
	if err != nil {
		return err
	}
	if err = change(&next, rows); err != nil {
		return err
	}
	s.st.Egress, s.st.Accounts = next, rows
	if err = s.st.hydrateProxies(); err == nil {
		err = s.saveGroupStateLocked()
	}
	if err != nil {
		s.st.Egress, s.st.Accounts = old, accts
		return config.ModelFailure(500, "proxy_save_failed", "代理配置保存失败")
	}
	return nil
}
func (c ProxyCatalog) index(id string) int {
	return slices.IndexFunc(c.Proxies, func(p config.EgressProxy) bool { return p.ID == id })
}
func (s *Store) PutProxy(id string, v config.EgressProxy, password *string, rev uint64) (string, error) {
	err := s.mutateProxies(rev, func(c *ProxyCatalog, _ []*accounts.Account) error {
		i := c.index(id)
		if id != "" && i < 0 {
			return config.ModelFailure(404, "proxy_missing", "代理不存在")
		}
		if i >= 0 {
			v.CreatedAt = c.Proxies[i].CreatedAt
			v.Password = c.Proxies[i].Password
		} else {
			v.CreatedAt = time.Now().Unix()
			v.Password = ""
			id = codearts.RandomHex(12)
		}
		if password != nil {
			v.Password = *password
		}
		if v.BackupID != "" && (v.BackupID == id || c.index(v.BackupID) < 0) {
			return config.ModelFailure(400, "invalid_backup", "请选择其他现有代理作为备用代理")
		}
		v.ID = id
		v.Revision = c.Revision
		if err := v.Validate(); err != nil {
			return err
		}
		if i < 0 {
			c.Proxies = append(c.Proxies, v)
		} else {
			c.Proxies[i] = v
		}
		return nil
	})
	return id, err
}
func (s *Store) BindProxy(account, id string, rev uint64) error {
	return s.mutateProxies(rev, func(c *ProxyCatalog, rows []*accounts.Account) error {
		if id != "" {
			i := c.index(id)
			if i < 0 || !c.Proxies[i].Enabled {
				return config.ModelFailure(409, "proxy_unavailable", "代理不可用")
			}
		}
		for _, a := range rows {
			if a.ID == account {
				if id != "" && a.ProviderID() == provider.Custom {
					return config.ModelFailure(400, "direct_only", "自定义渠道仅支持直连")
				}
				a.ProxyFallbackOrigin = ""
				a.ProxyID = id
				return nil
			}
		}
		return config.ModelFailure(404, "account_missing", "账号不存在")
	})
}
func (s *Store) DeleteProxy(id string, rev uint64) error {
	return s.mutateProxies(rev, func(c *ProxyCatalog, rows []*accounts.Account) error {
		i := c.index(id)
		if i < 0 {
			return config.ModelFailure(404, "proxy_missing", "代理不存在")
		}
		n := 0
		for _, a := range rows {
			if a.ProxyID == id {
				n++
			}
		}
		for _, service := range s.st.ExternalSearch.Services {
			if service.ProxyID == id {
				return config.ModelFailure(409, "proxy_in_use", "仍有搜索服务绑定此代理")
			}
		}
		if n > 0 {
			return config.ModelFailure(409, "proxy_in_use", fmt.Sprintf("仍有 %d 个账号绑定此代理", n))
		}
		for _, p := range c.Proxies {
			if p.BackupID == id {
				return config.ModelFailure(409, "proxy_in_use", "仍被其他代理用作备用出口")
			}
		}
		c.Proxies = slices.Delete(c.Proxies, i, i+1)
		return nil
	})
}

// SweepProxyExpiry publishes expiry and the resulting account bindings together.
// An in-flight attempt continues to own its old snapshot.
func (s *Store) SweepProxyExpiry(now int64) error {
	s.mu.RLock()
	revision := s.st.Egress.Revision
	due := func(p config.EgressProxy) bool { return p.Enabled && p.ExpiresAt > 0 && p.ExpiresAt <= now }
	needed := slices.ContainsFunc(s.st.Egress.Proxies, due)
	s.mu.RUnlock()
	if !needed {
		return nil
	}
	return s.mutateProxies(revision, func(c *ProxyCatalog, rows []*accounts.Account) error {
		byID := make(map[string]config.EgressProxy, len(c.Proxies))
		for _, p := range c.Proxies {
			byID[p.ID] = p
		}
		for i, p := range c.Proxies {
			if !due(p) {
				continue
			}
			c.Proxies[i].Enabled = false
			c.Proxies[i].Expired = true
			c.Proxies[i].Revision = c.Revision
			target, ok := fallbackTarget(p, byID, now)
			if !ok {
				continue
			}
			for _, a := range rows {
				if a.ProxyID == p.ID {
					if a.ProxyFallbackOrigin == "" {
						a.ProxyFallbackOrigin = p.ID
					}
					a.ProxyID = target
				}
			}
		}
		return nil
	})
}

func fallbackTarget(p config.EgressProxy, byID map[string]config.EgressProxy, now int64) (string, bool) {
	seen := map[string]bool{p.ID: true}
	for p.FallbackMode == "proxy" {
		next, ok := byID[p.BackupID]
		if !ok || seen[next.ID] {
			return "", false
		}
		seen[next.ID] = true
		if next.Enabled && (next.ExpiresAt == 0 || next.ExpiresAt > now) {
			return next.ID, true
		}
		p = next
	}
	return "", p.FallbackMode == "direct"
}
