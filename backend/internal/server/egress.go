package server

import (
	"codearts2api/internal/accounts"
	"codearts2api/internal/config"
	"codearts2api/internal/egress"
	"codearts2api/internal/storage"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const proxiesPath = "/admin/api/proxies"

type proxyTest struct {
	Country  string        `json:"country,omitempty"`
	City     string        `json:"city,omitempty"`
	Quality  *proxyQuality `json:"quality,omitempty"`
	Revision uint64        `json:"revision"`
	At       int64         `json:"at"`
	IP       string        `json:"ip,omitempty"`
	Latency  int64         `json:"latency_ms"`
	Error    string        `json:"error,omitempty"`
}
type proxyTestResults struct {
	sync.Mutex
	results map[string]proxyTest
	target  string
}

func (s *Server) accountContext(ctx context.Context, a *accounts.Account) context.Context {
	if a == nil {
		return ctx
	}
	return s.Egress.BindRoute(ctx, a.ID, a.ProxyID, a.Egress, a.ProxyFallbackOrigin != "")
}
func (s *Server) probeProxy(ctx context.Context, p config.EgressProxy) proxyTest {
	result := proxyTest{Revision: p.Revision, At: time.Now().Unix()}
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	ctx = s.Egress.Bind(ctx, "probe", p.ID, &p)
	target := s.proxyTests.target
	if target == "" {
		target = "https://ipwho.is/"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err == nil {
		resp, e := egress.Do(probeClient, req)
		if e == nil {
			defer resp.Body.Close()
			raw, e := io.ReadAll(io.LimitReader(resp.Body, 8193))
			if e == nil && resp.StatusCode == 200 && len(raw) <= 8192 {
				var geo struct{ IP, Country, City string }
				address := strings.TrimSpace(string(raw))
				if json.Unmarshal(raw, &geo) == nil && geo.IP != "" {
					address = geo.IP
					result.Country = geo.Country
					result.City = geo.City
				}
				if ip := net.ParseIP(address); ip != nil {
					result.IP = ip.String()
				}
			}
		}
	}
	if result.IP == "" {
		result.Error = "未能通过代理获取出口 IP"
	}
	result.Latency = time.Since(start).Milliseconds()
	return result
}
func (s *Server) handleProxies(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	path := strings.TrimPrefix(r.URL.Path, proxiesPath)
	id, action, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	var err error
	switch {
	case r.Method == "GET" && (path == "" || id != "" && action == "accounts"), r.Method == "POST" && id != "" && (action == "test" || action == "quality-check"):
		c, rows := s.Store.ProxySnapshot()
		if path == "" {
			proxies := make([]map[string]any, 0, len(c.Proxies))
			counts := map[string]int{}
			for _, a := range rows {
				counts[a.ProxyID]++
			}
			s.proxyTests.Lock()
			for _, p := range c.Proxies {
				v := map[string]any{"id": p.ID, "name": p.Name, "protocol": p.Protocol, "host": p.Host, "port": p.Port, "username": p.Username, "password_set": p.Password != "", "enabled": p.Enabled, "account_count": counts[p.ID], "expiry_warn_days": p.WarnDays, "created_at": p.CreatedAt, "expires_at": p.ExpiresAt, "expired": p.Expired, "fallback_mode": p.FallbackMode, "backup_proxy_id": p.BackupID}
				if last, ok := s.proxyTests.results[p.ID]; ok && last.Revision == p.Revision {
					v["last_test"] = last
				}
				proxies = append(proxies, v)
			}
			s.proxyTests.Unlock()
			writeJSON(w, 200, map[string]any{"revision": c.Revision, "proxies": proxies, "accounts": rows})
			return
		}
		for _, p := range c.Proxies {
			if p.ID != id {
				continue
			}
			if action == "accounts" {
				out := []storage.ProxyAccount{}
				for _, a := range rows {
					if a.ProxyID == id {
						out = append(out, a)
					}
				}
				writeJSON(w, 200, map[string]any{"accounts": out})
				return
			}
			var result proxyTest
			if action == "quality-check" {
				result = s.checkProxyQuality(r.Context(), p)
			} else {
				result = s.probeProxy(r.Context(), p)
			}
			if r.Context().Err() != nil {
				return
			}
			s.proxyTests.Lock()
			if s.proxyTests.results == nil {
				s.proxyTests.results = map[string]proxyTest{}
			}
			if prev := s.proxyTests.results[id]; prev.Revision == result.Revision && result.Quality == nil {
				result.Quality = prev.Quality
			}
			s.proxyTests.results[id] = result
			s.proxyTests.Unlock()
			writeJSON(w, 200, result)
			return
		}
		writeErr(w, 404, "代理不存在", "invalid_request_error")
		return
	case r.Method == "POST" && path == "/export":
		var b struct {
			IDs []string `json:"ids"`
			Rev uint64   `json:"expected_revision"`
		}
		if _, ok := decodeModelObject(w, r, 1<<20, &b, "ids", "expected_revision"); !ok {
			return
		}
		out, e := s.Store.ExportProxies(b.IDs, b.Rev)
		if e != nil {
			writeModelError(w, e, 400)
			return
		}
		writeJSON(w, 200, map[string]any{"type": "sub2api-data", "version": 1, "exported_at": time.Now().UTC(), "proxies": out, "accounts": []any{}})
		return
	case r.Method == "POST" && path == "/import":
		var b struct {
			Rows []storage.ProxyTransfer `json:"proxies"`
			Rev  uint64                  `json:"expected_revision"`
		}
		if _, ok := decodeModelObject(w, r, 4<<20, &b, "proxies", "expected_revision"); !ok {
			return
		}
		n, e := s.Store.ImportProxies(b.Rows, b.Rev)
		if e != nil {
			writeModelError(w, e, 400)
			return
		}
		writeJSON(w, 200, n)
		return
	case r.Method == "GET" && action == "credentials" && id != "":
		c, _ := s.Store.ProxySnapshot()
		for _, p := range c.Proxies {
			if p.ID == id {
				writeJSON(w, 200, map[string]string{"password": p.Password})
				return
			}
		}
		writeErr(w, 404, "代理不存在", "invalid_request_error")
		return
	case r.Method == "PUT" && path == "/binding":
		var b struct {
			Account string `json:"account_id"`
			ID      string `json:"proxy_id"`
			Rev     uint64 `json:"expected_revision"`
		}
		if _, ok := decodeModelObject(w, r, 8192, &b, "account_id", "proxy_id", "expected_revision"); !ok {
			return
		}
		err = s.Store.BindProxy(b.Account, b.ID, b.Rev)
	case r.Method == "POST" && path == "" || r.Method == "PUT" && id != "" && action == "":
		var b struct {
			Name         string  `json:"name"`
			Protocol     string  `json:"protocol"`
			Host         string  `json:"host"`
			Port         int     `json:"port"`
			Username     string  `json:"username"`
			WarnDays     *int    `json:"expiry_warn_days"`
			ExpiresAt    *int64  `json:"expires_at"`
			FallbackMode *string `json:"fallback_mode"`
			BackupID     *string `json:"backup_proxy_id"`
			Password     *string `json:"password"`
			Enabled      bool    `json:"enabled"`
			Rev          uint64  `json:"expected_revision"`
		}
		if _, ok := decodeModelObject(w, r, 8192, &b, "name", "protocol", "host", "port", "enabled", "expected_revision"); !ok {
			return
		}
		v := config.EgressProxy{WarnDays: 7, Name: b.Name, Protocol: b.Protocol, Host: b.Host, Port: b.Port, Username: b.Username, Enabled: b.Enabled}
		if id != "" {
			c, _ := s.Store.ProxySnapshot()
			for _, old := range c.Proxies {
				if old.ID == id {
					v.WarnDays = old.WarnDays
					v.Expired = old.Expired && !v.Enabled
					v.ExpiresAt, v.FallbackMode, v.BackupID = old.ExpiresAt, old.FallbackMode, old.BackupID
					break
				}
			}
		}
		if b.WarnDays != nil {
			v.WarnDays = *b.WarnDays
		}
		if b.ExpiresAt != nil {
			v.ExpiresAt = *b.ExpiresAt
		}
		if b.FallbackMode != nil {
			v.FallbackMode = *b.FallbackMode
		}
		if b.BackupID != nil {
			v.BackupID = *b.BackupID
		}
		id, err = s.Store.PutProxy(id, v, b.Password, b.Rev)
	case r.Method == "DELETE" && id != "" && action == "":
		rev, _ := strconv.ParseUint(r.URL.Query().Get("expected_revision"), 10, 64)
		err = s.Store.DeleteProxy(id, rev)
		if err == nil {
			s.proxyTests.Lock()
			delete(s.proxyTests.results, id)
			s.proxyTests.Unlock()
		}
	default:
		writeErr(w, 405, "不支持该操作", "invalid_request_error")
		return
	}
	if err != nil {
		writeModelError(w, err, 400)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "id": id})
}
