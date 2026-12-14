package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"codearts2api/internal/raccoon"
	"codearts2api/internal/storage"
)

func raccoonTrial(t *testing.T) (*Server, string, *atomic.Int32) {
	t.Helper()
	var calls, statusChecks atomic.Int32
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case raccoon.OfficeV3Prefix + raccoon.SettingInfoPath:
			state := "claimable"
			if statusChecks.Add(1) > 1 {
				state = "claimed"
			}
			_, _ = io.WriteString(w, `{"code":0,"data":{"daily_point_claim":{"enabled":true,"status":"`+state+`","points":300}}}`)
		case raccoon.PointsV1Prefix + raccoon.BalancePath:
			_, _ = io.WriteString(w, `{"code":0,"data":{"available_points":1200,"daily_points":900}}`)
		case raccoon.PointsV2Prefix + raccoon.BillsPath:
			_, _ = io.WriteString(w, `{"code":0,"data":{"items":[]}}`)
		case raccoon.AuthPrefix + raccoon.LoginCodePath:
			calls.Add(1)
			_, _ = io.WriteString(w, `{"code":0,"data":{"access_token":"test-access-private.eyJleHAiOjQxMDI0NDQ4MDB9.test","refresh_token":"test-refresh-private"}}`)
		case raccoon.AuthPrefix + raccoon.UserInfoPath:
			_, _ = io.WriteString(w, `{"code":0,"data":{"uid":"test-user","phone":"13800138000","trusted_device":{"bound":true}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(upstream.Close)
	st, err := storage.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateSettings(func(cfg *storage.Settings) { cfg.AdminPassword = "test-admin-only" }); err != nil {
		t.Fatal(err)
	}
	// Hash the fixture password before issuing a session, as in production.
	if err := st.Save(); err != nil {
		t.Fatal(err)
	}
	s := newConfiguredServer(st)
	s.BindClaimJobs(t.Context())
	adapter := raccoon.New()
	adapter.HTTP = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		clone := req.Clone(req.Context())
		clone.URL.Host = upstream.Listener.Addr().String()
		return upstream.Client().Transport.RoundTrip(clone)
	})}
	if err := s.Providers.Register(adapter); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		events, err := json.Marshal([]any{st.Logs(0), st.AuditEvents()})
		if err != nil {
			t.Fatal(err)
		}
		for _, marker := range []string{"code-private", "test-access-private", "test-refresh-private", "/auth/callback?"} {
			if bytes.Contains(events, []byte(marker)) {
				t.Fatal("private marker in log or audit trail")
			}
		}
	})
	panel := httptest.NewUnstartedServer(s.Handler())
	panel.Config.Addr = panel.Listener.Addr().String()
	panel.Start()
	t.Cleanup(panel.Close)
	return s, panel.URL, &calls
}

func TestRaccoonLoopback(t *testing.T) {
	s, base, calls := raccoonTrial(t)
	owner, other := adminTestCookie(s, "test-admin-only"), adminTestCookie(s, "test-admin-only")
	post := func(cookie *http.Cookie, want int, body map[string]any, proxy bool) map[string]string {
		t.Helper()
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r, err := http.NewRequest("POST", base+"/admin/api/provider-login", bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		r.Header.Set("Origin", base)
		if proxy {
			r.Header.Set("X-Forwarded-For", "127.0.0.1")
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		raw, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != want {
			t.Fatalf("%v got %d want %d", body["action"], res.StatusCode, want)
		}
		if bytes.Contains(raw, []byte("code-private")) || bytes.Contains(raw, []byte("test-access-private")) {
			t.Fatal("secret in response")
		}
		var data map[string]any
		if err := json.Unmarshal(raw, &data); err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for k, v := range data {
			out[k], _ = v.(string)
		}
		return out
	}
	start := map[string]any{"provider": "raccoon", "action": "start", "loopback": true}
	if post(owner, 200, start, true)["notification"] != "" {
		t.Fatal("proxy enabled")
	}
	a, b := post(owner, 200, start, false), post(owner, 200, start, false)
	callback := func(login map[string]string) string {
		u, err := url.Parse(login["url"])
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if q.Get("redirect") != base+"/auth/callback" || q.Get("desktop_callback") != "loopback" || login["notification"] == "" {
			t.Fatal("missing loopback")
		}
		return q.Get("redirect") + "?code=code-private&state=" + q.Get("state")
	}
	input := callback(a)
	deliver := func(cookie *http.Cookie, raw string, status int) string {
		return post(cookie, status, map[string]any{"provider": "raccoon", "action": "callback", "input": raw}, false)["notification"]
	}
	for _, bad := range []string{input + "&code=x", input + "&state=x", strings.Replace(input, base, "http://127.0.0.1:1", 1), strings.Replace(input, "/auth/", "/other/", 1), base + "/auth/callback?code=x"} {
		deliver(owner, bad, 400)
	}
	deliver(nil, input, 401)
	deliver(other, input, 404)
	for range 2 {
		if deliver(owner, input, 200) != a["notification"] {
			t.Fatal("wrong flow")
		}
	}
	deliver(owner, strings.Replace(input, "code-private", "different", 1), 409)
	check := map[string]any{"action": "check", "session_id": a["session_id"]}
	post(other, 400, check, false)
	post(owner, 200, map[string]any{"action": "cancel", "session_id": b["session_id"]}, false)
	deliver(owner, callback(b), 410)
	if calls.Load() != 0 {
		t.Fatal("premature exchange")
	}
	preview := post(owner, 200, check, false)["preview_id"]
	if preview == "" || post(owner, 200, check, false)["preview_id"] != preview || calls.Load() != 1 || len(s.Store.Accounts()) != 0 {
		t.Fatal("preview or exchange")
	}
	post(owner, 200, map[string]any{"action": "complete", "session_id": a["session_id"], "preview_id": preview}, false)
	if len(s.Store.Accounts()) != 1 {
		t.Fatal("not saved")
	}
	deliver(owner, input, 409)
}

func TestRaccoonBrowser(t *testing.T) {
	if os.Getenv("RACCOON_BROWSER_TEST") != "1" {
		t.Skip("requires Playwright Firefox and Chromium")
	}
	for _, browser := range []string{"chromium", "firefox"} {
		t.Run(browser, func(t *testing.T) {
			s, base, calls := raccoonTrial(t)
			cmd := exec.Command("node", "../../../frontend/raccoon-browser.mjs", base, browser)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
			if calls.Load() != 2 || len(s.Store.Accounts()) != 1 {
				t.Fatal("unexpected saved accounts or exchanges")
			}
		})
	}
}
