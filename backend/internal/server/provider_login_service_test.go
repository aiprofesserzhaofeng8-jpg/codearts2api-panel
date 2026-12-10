package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/officeace"
	"codearts2api/internal/raccoon"
	"codearts2api/internal/storage"
)

func TestProviderLoginHTTPErrorAndRequestBoundaries(t *testing.T) {
	for _, test := range []struct {
		kind   accounts.LoginErrorKind
		status int
		typ    string
	}{
		{accounts.LoginInvalid, 400, "invalid_request_error"}, {accounts.LoginMissing, 404, "invalid_request_error"},
		{accounts.LoginExpired, 410, "invalid_request_error"}, {accounts.LoginConflict, 409, "invalid_request_error"},
		{accounts.LoginInternal, 500, "server_error"}, {accounts.LoginCapacity, 429, "rate_limit_error"}, {accounts.LoginUpstream, 502, "upstream_error"},
	} {
		w := httptest.NewRecorder()
		writeLoginError(w, &accounts.LoginError{Kind: test.kind, Message: "fixture error"})
		var body struct {
			Error struct{ Message, Type string }
		}
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		if w.Code != test.status || body.Error.Type != test.typ || body.Error.Message != "fixture error" {
			t.Fatalf("error mapping: %d %s", w.Code, w.Body.String())
		}
	}
	st, err := storage.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	st.UpdateSettings(func(c *storage.Settings) { c.AdminPassword = "fixture-admin" })
	s := newConfiguredServer(st)
	for _, route := range []string{"/admin/api/provider-login", "/admin/api/provider-import"} {
		for _, test := range []struct {
			method, body, auth string
			status             int
		}{
			{"POST", `{}`, "", 401}, {"GET", `{}`, "fixture-admin", 405},
			{"POST", `{`, "fixture-admin", 400}, {"POST", `{"input":"` + strings.Repeat("x", 257<<10) + `"}`, "fixture-admin", 400},
		} {
			r := httptest.NewRequest(test.method, route, strings.NewReader(test.body))
			if test.auth != "" {
				r.AddCookie(adminTestCookie(s, test.auth))
			}
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			if w.Code != test.status {
				t.Fatalf("%s %s want %d got %d", test.method, route, test.status, w.Code)
			}
		}
	}
	if len(st.Accounts()) != 0 {
		t.Fatal("invalid request mutated accounts")
	}
}

func TestProviderLoginPersistenceFailureCanRetryWithoutExchange(t *testing.T) {
	calls := 0
	s, _, _ := nativeWBServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/plugin/auth/state":
			io.WriteString(w, `{"code":0,"data":{"state":"fixture-state","authUrl":"https://www.codebuddy.cn/login?state=fixture-state"}}`)
		case "/v2/plugin/auth/token":
			calls++
			io.WriteString(w, `{"code":0,"data":{"accessToken":"fixture-access","refreshToken":"fixture-refresh","expiresIn":7200}}`)
		case "/v2/plugin/login/account":
			io.WriteString(w, `{"code":0,"data":{"uid":"fixture-user","nickname":"Fixture"}}`)
		default:
			t.Errorf("unexpected upstream route %s", r.URL.Path)
		}
	})
	start := providerAdmin(s, `{"action":"start","provider":"workbuddy"}`)
	if start.Code != 200 {
		t.Fatal(start.Body.String())
	}
	var started, preview map[string]any
	_ = json.Unmarshal(start.Body.Bytes(), &started)
	check := providerAdmin(s, string(mustJSON(map[string]any{"action": "check", "session_id": started["session_id"]})))
	if check.Code != 200 {
		t.Fatal(check.Body.String())
	}
	_ = json.Unmarshal(check.Body.Bytes(), &preview)
	body := string(mustJSON(map[string]any{"action": "complete", "session_id": started["session_id"], "preview_id": preview["preview_id"]}))
	dir := filepath.Dir(s.Store.Path())
	if err := os.Rename(dir, dir+"-saved"); err != nil {
		t.Fatal(err)
	}
	restored := false
	t.Cleanup(func() {
		if !restored {
			_ = os.Remove(dir)
			_ = os.Rename(dir+"-saved", dir)
		}
	})
	if err := os.WriteFile(dir, []byte("fixture blocks persistence"), 0600); err != nil {
		t.Fatal(err)
	}
	failed := providerAdmin(s, body)
	if failed.Code != 409 || !strings.Contains(failed.Body.String(), "保存失败") {
		t.Fatalf("failed save: %d %s", failed.Code, failed.Body.String())
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir+"-saved", dir); err != nil {
		t.Fatal(err)
	}
	restored = true
	saved := providerAdmin(s, body)
	if saved.Code != 200 || calls != 1 || len(s.Store.Accounts()) != 1 {
		t.Fatalf("retry: %d calls %d", saved.Code, calls)
	}
	if replay := providerAdmin(s, body); replay.Code != 200 || len(s.Store.Accounts()) != 1 || calls != 1 {
		t.Fatal("save replay mutated accounts")
	}
	reloaded, err := storage.Open(s.Store.Path())
	if err != nil || len(reloaded.Accounts()) != 1 {
		t.Fatal("saved account not recoverable", err)
	}
}

func TestOfficeAceProviderLoginStartThroughAdminAPI(t *testing.T) {
	st, err := storage.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	st.UpdateSettings(func(c *storage.Settings) { c.AdminPassword = "admin-fixture" })
	s := newConfiguredServer(st)
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != officeace.AuthStatePath {
			t.Error("unexpected OfficeAce route")
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, `{"state":"fixture-state"}`)
	}))
	defer cloud.Close()
	client := officeace.New()
	client.CloudBase = cloud.URL
	if err := s.Providers.Register(client); err != nil {
		t.Fatal(err)
	}
	start := providerAdmin(s, `{"action":"start","provider":"officeace","scope":"cn"}`)
	if start.Code != 200 {
		t.Fatalf("officeace start failed: %d %s", start.Code, start.Body.String())
	}
	var res map[string]any
	if err := json.Unmarshal(start.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	urlStr, _ := res["url"].(string)
	if !strings.HasPrefix(urlStr, "https://auth.huaweicloud.com/authui/login.html?") {
		t.Fatalf("unexpected authorization URL: %s", urlStr)
	}
	if res["provider"] != "officeace" || res["scope"] != "cn" {
		t.Fatalf("unexpected start response: %+v", res)
	}
}

func TestOfficeAceCallbackThroughAdminAPI(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		name := "preview"
		if timeout {
			name = "timeout"
		}
		t.Run(name, func(t *testing.T) {
			const state = "admin-private-state"
			const code = "admin-private-code"
			var tokens atomic.Int32
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case officeace.AuthStatePath:
					io.WriteString(w, `{"state":"admin-private-state"}`)
				case "/token":
					tokens.Add(1)
					if timeout {
						select {
						case <-r.Context().Done():
						case <-time.After(2 * time.Second):
						}
						return
					}
					io.WriteString(w, `{"credentials":{"access_key_id":"fixture-ak","secret_access_key":"fixture-sk","security_token":"fixture-ticket"}}`)
				case officeace.PermissionPath:
					io.WriteString(w, `{"account_id":"fixture-account"}`)
				default:
					t.Error("unexpected upstream route")
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			c := officeace.New()
			c.CloudBase = srv.URL
			c.TokenURL = srv.URL + "/token"
			c.HTTP = srv.Client()

			st, err := storage.Open(filepath.Join(t.TempDir(), "state.json"))
			if err != nil {
				t.Fatal(err)
			}
			st.UpdateSettings(func(c *storage.Settings) { c.AdminPassword = "admin-fixture" })
			s := newConfiguredServer(st)
			if err := s.Providers.Register(c); err != nil {
				t.Fatal(err)
			}
			start := providerAdmin(s, `{"action":"start","provider":"officeace","scope":"cn"}`)
			if start.Code != 200 {
				t.Fatalf("officeace start failed: %d %s", start.Code, start.Body.String())
			}
			var res map[string]any
			if err := json.Unmarshal(start.Body.Bytes(), &res); err != nil {
				t.Fatal(err)
			}
			urlStr, _ := res["url"].(string)
			if !strings.HasPrefix(urlStr, "https://auth.huaweicloud.com/authui/login.html?") {
				t.Fatalf("unexpected authorization URL: %s", urlStr)
			}
			if res["provider"] != "officeace" || res["scope"] != "cn" {
				t.Fatalf("unexpected start response: %+v", res)
			}

			if timeout {
				c.HTTP.Timeout = 250 * time.Millisecond
			}
			check := func(input string, want int) string {
				w := providerAdmin(s, string(mustJSON(map[string]any{"action": "check", "session_id": res["session_id"], "input": input})))
				if w.Code != want || strings.Contains(w.Body.String(), code) || strings.Contains(w.Body.String(), state) {
					t.Fatalf("expected HTTP %d, received %d or unsafe body", want, w.Code)
				}
				return w.Body.String()
			}
			uri := srv.URL + officeace.AuthCallbackPath + "?state=" + state + "&code=" + code
			if timeout {
				check(uri, 502)
				if !strings.Contains(check(uri+"-B", 409), "本次授权已提交过其他授权码") {
					t.Fatal("missing adapter conflict")
				}
				if !strings.Contains(check(uri, 502), "重新生成登录链接") {
					t.Fatal("missing recovery instruction")
				}
			} else {
				if !strings.Contains(check(uri, 200), `"preview_id"`) {
					t.Fatal("missing preview")
				}
				check(uri, 200)
				if !strings.Contains(check(uri+"-B", 409), "已核对其他回调") {
					t.Fatal("missing preview digest conflict")
				}
			}
			if tokens.Load() != 1 {
				t.Fatalf("token requests: %d", tokens.Load())
			}
		})
	}
}

func TestProviderLoginRaccoonCallback(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		name := "callback"
		if timeout {
			name = "timeout"
		}
		t.Run(name, func(t *testing.T) {
			const code = "raccoon-private-code"
			var exchanges atomic.Int32
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case raccoon.AuthPrefix + raccoon.LoginCodePath:
					exchanges.Add(1)
					if timeout {
						select {
						case <-r.Context().Done():
						case <-time.After(2 * time.Second):
						}
						return
					}
					if _, err := io.WriteString(w, `{"code":0,"data":{"access_token":"raccoon-fixture-access","refresh_token":"raccoon-fixture-refresh"}}`); err != nil {
						t.Errorf("write login response: %v", err)
					}
				case raccoon.AuthPrefix + raccoon.UserInfoPath:
					if _, err := io.WriteString(w, `{"code":0,"data":{"uid":"raccoon-u1","phone":"13800138000","trusted_device":{"bound":true}}}`); err != nil {
						t.Errorf("write user_info response: %v", err)
					}
				default:
					t.Errorf("unexpected upstream route: %s", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()

			c := raccoon.New()
			c.Origin = srv.URL
			c.HTTP = srv.Client()

			st, err := storage.Open(filepath.Join(t.TempDir(), "state.json"))
			if err != nil {
				t.Fatal(err)
			}
			if err := st.UpdateSettings(func(cfg *storage.Settings) { cfg.AdminPassword = "admin-fixture" }); err != nil {
				t.Fatal(err)
			}
			s := newConfiguredServer(st)
			if err := s.Providers.Register(c); err != nil {
				t.Fatal(err)
			}

			start := providerAdmin(s, `{"action":"start","provider":"raccoon","scope":"cn"}`)
			if start.Code != 200 {
				t.Fatalf("raccoon start failed: %d %s", start.Code, start.Body.String())
			}
			var res map[string]any
			if err := json.Unmarshal(start.Body.Bytes(), &res); err != nil {
				t.Fatal(err)
			}
			urlStr, _ := res["url"].(string)
			if !strings.HasPrefix(urlStr, srv.URL+raccoon.AuthorizePath+"?") {
				t.Fatalf("unexpected authorization URL: %s", urlStr)
			}
			parsed, err := url.Parse(urlStr)
			if err != nil {
				t.Fatal(err)
			}
			state := parsed.Query().Get("state")
			if state == "" {
				t.Fatal("missing state in authorize URL")
			}

			if timeout {
				c.HTTP.Timeout = 250 * time.Millisecond
			}
			check := func(input string, want int) string {
				w := providerAdmin(s, string(mustJSON(map[string]any{"action": "check", "session_id": res["session_id"], "input": input})))
				if w.Code != want || strings.Contains(w.Body.String(), code) || strings.Contains(w.Body.String(), state) {
					t.Fatalf("expected HTTP %d, received %d or unsafe body: %s", want, w.Code, w.Body.String())
				}
				return w.Body.String()
			}
			uri := "office-raccoon://auth/callback?state=" + state + "&code=" + code
			if timeout {
				check(uri, 502)
				if !strings.Contains(check(uri+"-B", 409), "本次授权已提交过其他授权码") {
					t.Fatal("missing adapter conflict")
				}
				if !strings.Contains(check(uri, 502), "重新生成登录链接") {
					t.Fatal("missing recovery instruction")
				}
			} else {
				if !strings.Contains(check(uri, 200), `"preview_id"`) {
					t.Fatal("missing preview")
				}
				check(uri, 200)
				if !strings.Contains(check(uri+"-B", 409), "已核对其他回调") {
					t.Fatal("missing preview digest conflict")
				}
			}
			if exchanges.Load() != 1 {
				t.Fatalf("exchange requests: %d", exchanges.Load())
			}
		})
	}
}
