package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"codearts2api/internal/accounts"
	"codearts2api/internal/raccoon"
	"codearts2api/internal/storage"
)

func verificationFixture(t *testing.T) (*Server, string, *atomic.Int32) {
	t.Helper()
	var submits atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case raccoon.OfficeV3Prefix + raccoon.SettingInfoPath:
			_, _ = io.WriteString(w, `{"code":0,"data":{"daily_point_claim":{"status":"claimable","enabled":true}}}`)
		case raccoon.PointsV2Prefix + "/daily-claim/prepare":
			_, _ = io.WriteString(w, `{"code":0,"data":{"claim_token":"ticket-private"}}`)
		case raccoon.PointsV2Prefix + "/daily-claim":
			var body map[string]string
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&body) != nil || body["claim_token"] != "ticket-private" || body["captcha_param"] != "fixture-proof" {
				t.Error("bad submission")
				w.WriteHeader(400)
				return
			}
			submits.Add(1)
			_, _ = io.WriteString(w, `{"code":0,"data":{"status":"claimed","granted_points":300}}`)
		case raccoon.PointsV1Prefix + raccoon.BalancePath:
			_, _ = io.WriteString(w, `{"code":0,"data":{"available_points":1200}}`)
		case raccoon.PointsV2Prefix + raccoon.BillsPath:
			_, _ = io.WriteString(w, `{"code":0,"data":{"items":[]}}`)
		default:
			t.Error("unexpected upstream route", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(up.Close)
	st, err := storage.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = st.UpdateSettings(func(cfg *storage.Settings) { cfg.AdminPassword = "test-admin-only" }); err != nil {
		t.Fatal(err)
	}
	adapter := raccoon.New()
	adapter.HTTP, adapter.Origin = up.Client(), up.URL
	for _, id := range []string{"A", "B", "C"} {
		raw, identity, err := adapter.Normalize(json.RawMessage(`{"uid":"` + id + `","access_token":"mock-private","expires_at_unix":4102444800}`))
		if err != nil {
			t.Fatal(err)
		}
		st.UpsertAccount(&accounts.Account{ID: id, Name: "Demo " + id, Enabled: true, Provider: "raccoon", ExternalID: identity.ID, Scope: identity.Scope, Credentials: raw, LastClaimState: "verification_required"})
	}
	if err = st.Save(); err != nil {
		t.Fatal(err)
	}
	s := newConfiguredServer(st)
	if err = s.Providers.Register(adapter); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(s.Handler())
	t.Cleanup(server.Close)
	return s, server.URL, &submits
}

func TestClaimVerificationAdmin(t *testing.T) {
	s, base, count := verificationFixture(t)
	cookie := adminTestCookie(s, "test-admin-only")
	post := func(origin string, c *http.Cookie, body string, want int) map[string]string {
		req, err := http.NewRequest("POST", base+"/admin/api/claim/verify", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if c != nil {
			req.AddCookie(c)
		}
		req.Header.Set("Origin", origin)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		if res.StatusCode != want {
			t.Fatal("status", res.StatusCode, want)
		}
		if want != 200 {
			return nil
		}
		var out map[string]string
		if err = json.NewDecoder(res.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		for _, v := range out {
			if strings.Contains(v, "private") || strings.Contains(v, "fixture-proof") {
				t.Fatal("sensitive response")
			}
		}
		return out
	}
	prepare := `{"action":"prepare","id":"A"}`
	post(base, nil, prepare, 401)
	post("null", cookie, prepare, 403)
	post(base, cookie, `{"action":"submit","id":"A"}`, 400)
	out := post(base, cookie, prepare, 200)
	if out["state"] != "ready" || out["session_id"] == "" {
		t.Fatal(out["state"])
	}
	submit := `{"action":"submit","id":"A","session_id":"` + out["session_id"] + `","proof":"fixture-proof"}`
	if post(base, adminTestCookie(s, "test-admin-only"), submit, 200)["state"] != "expired" {
		t.Fatal("cross-session")
	}
	if post(base, cookie, submit, 200)["state"] != "claimed" || post(base, cookie, submit, 200)["state"] != "expired" || count.Load() != 1 {
		t.Fatal("commit or replay")
	}
	logs, err := json.Marshal(s.Store.AuditEvents())
	if err != nil || strings.Contains(string(logs), "private") || strings.Contains(string(logs), "fixture-proof") || strings.Contains(string(logs), out["session_id"]) {
		t.Fatal("audit exposed verification data")
	}
}

func TestClaimVerificationBrowser(t *testing.T) {
	if os.Getenv("RACCOON_BROWSER_TEST") != "1" {
		t.Skip("requires Firefox and Chromium")
	}
	for _, name := range []string{"chromium", "firefox"} {
		t.Run(name, func(t *testing.T) {
			_, base, count := verificationFixture(t)
			cmd := exec.Command("node", "../../../frontend/verify-browser.mjs", base, name)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
			if count.Load() != 3 {
				t.Fatal("incorrect claim count", count.Load())
			}
		})
	}
}
