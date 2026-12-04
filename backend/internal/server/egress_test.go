package server

import (
	"codearts2api/internal/accounts"
	"codearts2api/internal/config"
	"codearts2api/internal/egress"
	"codearts2api/internal/storage"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProxyManagementBindingAndSecret(t *testing.T) {
	s := newAdminTestServer(t, "alpha")
	s.Egress = new(egress.Pool)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "203.0.113.7") }))
	defer proxy.Close()
	s.proxyTests.target = "http://ip.invalid"
	var untrusted = httptest.NewRecorder()
	s.Handler().ServeHTTP(untrusted, httptest.NewRequest("GET", proxiesPath, nil))
	if untrusted.Code == 200 {
		t.Fatal("unguarded")
	}
	call := func(method, path, body string, status int) string {
		t.Helper()
		res := adminProbeRequest(t, s, method, proxiesPath+path, body)
		text := res.Body.String()
		if strings.Contains(text, "p-private") || res.Code != status {
			t.Fatalf("unexpected %s %s %d: %s", method, path, res.Code, text)
		}
		return text
	}
	write := func(rev int, pass string) string {
		return fmt.Sprintf(`{"expected_revision":%d,"name":"edge","host":"127.0.0.1","port":%d,"protocol":"http","enabled":true,"username":"fixture"%s}`, rev, proxy.Listener.Addr().(*net.TCPAddr).Port, pass)
	}
	var result struct{ ID string }
	json.Unmarshal([]byte(call("POST", "", write(1, `,"password":"p-private"`), 200)), &result)
	id := result.ID
	call("PUT", "/binding", fmt.Sprintf(`{"expected_revision":2,"account_id":"alpha","proxy_id":%q}`, id), 200)
	call("DELETE", "/"+id+"?expected_revision=3", "", 409)
	for _, req := range [][3]string{{"GET", "/admin/api/state", ""}, {"POST", "/admin/api/accounts", `{"action":"export","id":"alpha"}`}} {
		reply := adminProbeRequest(t, s, req[0], req[1], req[2])
		if reply.Code != 200 || strings.Contains(reply.Body.String(), "p-private") {
			t.Fatal("unsafe admin projection", req[1], reply.Code)
		}
	}
	call("PUT", "/"+id, write(2, ""), 409)
	call("PUT", "/"+id, write(3, ""), 200)
	reopened, err := storage.Open(s.Store.Path())
	if err != nil {
		t.Fatal(err)
	}
	if v := reopened.Account("alpha"); v.Egress == nil || v.Egress.Password != "p-private" || v.ProxyID != id {
		t.Fatal("binding lost after restart")
	}
	if !strings.Contains(call("GET", "/"+id+"/accounts", "", 200), "alpha") || !strings.Contains(call("POST", "/"+id+"/test", "", 200), "203.0.113.7") {
		t.Fatal("wrong references or probe")
	}
	proxy.Close()
	call("POST", "/"+id+"/test", "", 200)
	if !strings.Contains(call("GET", "", "", 200), "未能通过代理") {
		t.Fatal("failed probe not retained")
	}
	call("PUT", "/"+id, write(4, `,"password":""`), 200)
	if s.Store.Account("alpha").Egress.Password != "" {
		t.Fatal("password not cleared")
	}
	call("PUT", "/binding", `{"expected_revision":5,"account_id":"alpha","proxy_id":""}`, 200)
	call("DELETE", "/"+id+"?expected_revision=6", "", 200)
}
func TestAccountRetrySwitchesProxyAndReleases(t *testing.T) {
	s := newAdminTestServer(t, "a", "b")
	s.Egress = new(egress.Pool)
	s.Store.UpdateSettings(func(v *storage.Settings) { v.MaxRetries = 2 })
	var seen atomic.Int32
	for _, id := range []string{"a", "b"} {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Account") != id {
				t.Error("cross-account proxy")
			}
			if seen.Add(1) == 1 {
				w.WriteHeader(407)
			}
		}))
		defer upstream.Close()
		c, _ := s.Store.ProxySnapshot()
		pid, err := s.Store.PutProxy("", config.EgressProxy{Name: id, Host: "127.0.0.1", Port: upstream.Listener.Addr().(*net.TCPAddr).Port, Enabled: true, Protocol: "http"}, nil, c.Revision)
		if err != nil {
			t.Fatal(err)
		}
		if err = s.Store.BindProxy(id, pid, c.Revision+1); err != nil {
			t.Fatal(err)
		}
	}
	var visits []string
	_, err := s.withAccountRetry(t.Context(), 2*time.Second, func(ctx context.Context, a *accounts.Account) error {
		visits = append(visits, a.ID)
		req, _ := http.NewRequestWithContext(ctx, "GET", "http://fixture.invalid", nil)
		req.Header.Set("X-Account", a.ID)
		res, err := egress.Do(http.DefaultClient, req)
		if err == nil {
			res.Body.Close()
		}
		return err
	})
	if err != nil || len(visits) != 2 || visits[0] == visits[1] || seen.Load() != 2 {
		t.Fatal(visits, err)
	}
	for _, id := range visits {
		if a := s.Store.Account(id); a.Failures != 0 || a.CooldownUntil != 0 || s.Store.PoolSnapshot()[id].InFlight != 0 {
			t.Fatal("proxy failure damaged account or leaked lease")
		}
	}
}

func TestExpiryImportAndRecovery(t *testing.T) {
	s := newAdminTestServer(t, "a", "b", "c")
	st := s.Store
	rows := []storage.ProxyTransfer{
		{Name: "Primary", Protocol: "http", Host: "alpha.test", Port: 80, Username: "fixture", Password: "sample", Status: "active", Fallback: "proxy", BackupName: "Hop", ExpiresAt: 50, WarnDays: 9},
		{Name: "Hop", Protocol: "http", Host: "hop.test", Port: 80, Status: "inactive", Fallback: "proxy", BackupName: "Backup"},
		{Name: "Backup", Protocol: "http", Host: "beta.test", Port: 80, Status: "active", Fallback: "direct", ExpiresAt: 150},
		{Name: "Fixed", Protocol: "http", Host: "fixed.test", Port: 80, Status: "active", ExpiresAt: 50},
	}
	c, _ := st.ProxySnapshot()
	if n, err := st.ImportProxies(rows, c.Revision); err != nil || n.Created != 4 {
		t.Fatal(n, err)
	}
	c, _ = st.ProxySnapshot()
	primary, backup, fixed := c.Proxies[0].ID, c.Proxies[2].ID, c.Proxies[3].ID
	exported, err := st.ExportProxies([]string{primary}, c.Revision)
	if err != nil || len(exported) != 1 || exported[0].BackupName != "Hop" || exported[0].Password != "sample" || exported[0].WarnDays != 9 {
		t.Fatal("export mismatch", err)
	}
	for id, p := range map[string]string{"a": primary, "b": backup, "c": fixed} {
		c, _ = st.ProxySnapshot()
		if err = st.BindProxy(id, p, c.Revision); err != nil {
			t.Fatal(err)
		}
	}
	if err = st.SweepProxyExpiry(100); err != nil {
		t.Fatal(err)
	}
	if a := st.Account("a"); a.ProxyID != backup || a.ProxyFallbackOrigin != primary || a.Egress == nil || a.Egress.Name != "Backup" {
		t.Fatal("did not traverse inactive backup")
	}
	if a := st.Account("c"); a.ProxyID != fixed || a.Egress.Enabled || !a.Egress.Expired {
		t.Fatal("fixed route did not fail closed")
	}
	if err = st.SweepProxyExpiry(200); err != nil {
		t.Fatal(err)
	}
	reopened, err := storage.Open(st.Path())
	if err != nil {
		t.Fatal(err)
	}
	for id, origin := range map[string]string{"a": primary, "b": backup} {
		if a := reopened.Account(id); a.ProxyID != "" || a.Egress != nil || a.ProxyFallbackOrigin != origin {
			t.Fatal("wrong persistent direct route", id)
		}
	}
	c, _ = reopened.ProxySnapshot()
	if err = reopened.BindProxy("a", "", c.Revision); err != nil || reopened.Account("a").ProxyFallbackOrigin != "" {
		t.Fatal("manual rebinding did not clear fallback", err)
	}
}
func TestProxySecretEndpointsRequireAdmin(t *testing.T) {
	s := newAdminTestServer(t, "a")
	for _, r := range [][2]string{{"GET", "/x/credentials"}, {"POST", "/export"}} {
		req := httptest.NewRequest(r[0], proxiesPath+r[1], nil)
		out := httptest.NewRecorder()
		s.Handler().ServeHTTP(out, req)
		if out.Code != 401 && out.Code != 403 {
			t.Fatal(r, out.Code)
		}
	}
}
