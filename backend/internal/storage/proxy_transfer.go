package storage

import (
	"codearts2api/internal/accounts"
	"codearts2api/internal/codearts"
	"codearts2api/internal/config"
	"fmt"
	"strings"
	"time"
)

// ProxyTransfer uses Sub2API's portable, name-based backup references.
type ProxyTransfer struct {
	Key        string `json:"proxy_key,omitempty"`
	Name       string `json:"name"`
	Protocol   string `json:"protocol"`
	Host       string `json:"host"`
	Port       int    `json:"port"`
	Username   string `json:"username,omitempty"`
	Password   string `json:"password,omitempty"`
	Status     string `json:"status"`
	ExpiresAt  int64  `json:"expires_at,omitempty"`
	Fallback   string `json:"fallback_mode,omitempty"`
	BackupName string `json:"backup_proxy_name,omitempty"`
	WarnDays   int    `json:"expiry_warn_days,omitempty"`
}

func transferKey(protocol, host string, port int, user, password string) string {
	return fmt.Sprintf("%s|%s|%d|%s|%s", protocol, host, port, user, password)
}
func (s *Store) ExportProxies(ids []string, revision uint64) ([]ProxyTransfer, error) {
	c, _ := s.ProxySnapshot()
	if err := checkRevision(revision, c.Revision); err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, p := range c.Proxies {
		names[p.ID] = p.Name
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	out := []ProxyTransfer{}
	for _, p := range c.Proxies {
		if !want[p.ID] {
			continue
		}
		status := "active"
		if !p.Enabled {
			status = "inactive"
		}
		if p.Expired {
			status = "expired"
		}
		out = append(out, ProxyTransfer{transferKey(p.Protocol, p.Host, p.Port, p.Username, p.Password), p.Name, p.Protocol, p.Host, p.Port, p.Username, p.Password, status, p.ExpiresAt, p.FallbackMode, names[p.BackupID], p.WarnDays})
	}
	return out, nil
}

type ProxyImportResult struct {
	Created  int      `json:"created"`
	Skipped  int      `json:"skipped"`
	Failed   int      `json:"failed"`
	Warnings []string `json:"warnings,omitempty"`
}

func (s *Store) ImportProxies(rows []ProxyTransfer, revision uint64) (ProxyImportResult, error) {
	result := ProxyImportResult{}
	err := s.mutateProxies(revision, func(c *ProxyCatalog, _ []*accounts.Account) error {
		if len(rows) == 0 || len(rows) > 1000 {
			return config.ModelFailure(400, "invalid_import", "每批支持 1 至 1000 个代理")
		}
		type identity struct {
			scheme, host, user, password string
			port                         int
		}
		known := map[identity]int{}
		names := map[string]string{}
		register := func(p config.EgressProxy) {
			if _, ok := names[p.Name]; ok {
				names[p.Name] = ""
			} else {
				names[p.Name] = p.ID
			}
		}
		for i, p := range c.Proxies {
			known[identity{p.Protocol, p.Host, p.Username, p.Password, p.Port}] = i
			register(p)
		}
		backups := map[int]string{}
		for i, r := range rows {
			if r.Status != "" && r.Status != "active" && r.Status != "inactive" && r.Status != "expired" {
				result.Failed++
				result.Warnings = append(result.Warnings, fmt.Sprintf("第 %d 行状态无效", i+1))
				continue
			}
			k := identity{r.Protocol, r.Host, r.Username, r.Password, r.Port}
			index, exists := known[k]
			p := config.EgressProxy{Name: strings.TrimSpace(r.Name), Protocol: r.Protocol, Host: r.Host, Port: r.Port, Username: r.Username, Password: r.Password, ExpiresAt: r.ExpiresAt, FallbackMode: r.Fallback, WarnDays: r.WarnDays, Enabled: r.Status == "" || r.Status == "active", Expired: r.Status == "expired", Revision: c.Revision}
			if p.Name == "" {
				p.Name = "imported-proxy"
			}
			if p.FallbackMode == "proxy" {
				p.BackupID = "pending"
			}
			if err := p.Validate(); err != nil {
				result.Failed++
				result.Warnings = append(result.Warnings, fmt.Sprintf("第 %d 行：%s", i+1, err))
				continue
			}
			if exists {
				result.Skipped++
				old := c.Proxies[index]
				if r.Status == "" || old.Enabled == p.Enabled && old.Expired == p.Expired {
					continue
				}
				p.ID, p.CreatedAt, p.Name = old.ID, old.CreatedAt, old.Name
				c.Proxies[index] = p
			} else {
				p.ID, p.CreatedAt = codearts.RandomHex(12), time.Now().Unix()
				index = len(c.Proxies)
				known[k] = index
				register(p)
				c.Proxies = append(c.Proxies, p)
				result.Created++
			}
			if p.FallbackMode == "proxy" {
				backups[index] = r.BackupName
			} else {
				delete(backups, index)
			}
		}
		// Resolve names after import so backups may appear after their dependants.
		for index, n := range backups {
			p := &c.Proxies[index]
			id := names[n]
			if id == "" || id == p.ID {
				p.FallbackMode, p.BackupID = "none", ""
				result.Warnings = append(result.Warnings, fmt.Sprintf("%s：未找到唯一的备用代理，已保留固定绑定", p.Name))
			} else {
				p.BackupID = id
			}
		}
		return nil
	})
	if err != nil {
		return ProxyImportResult{}, err
	}
	return result, nil
}
