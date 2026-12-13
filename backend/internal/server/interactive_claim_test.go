package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/provider"
	"codearts2api/internal/raccoon"
)

func TestInteractiveClaimPrepareSubmitAndVerifyPage(t *testing.T) {
	var submitCount atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case raccoon.OfficeV3Prefix + raccoon.SettingInfoPath:
			_, _ = io.WriteString(w, `{"code":0,"data":{"available_points":9600,"daily_point_claim":{"enabled":true,"status":"claimable","points":300,"business_date_timestamp":1797091200000}}}`)
		case raccoon.AuthPrefix + raccoon.UserInfoPath:
			_, _ = io.WriteString(w, `{"code":0,"data":{"uid":"u1","trusted_device":{"bound":true,"needs_bind":false,"needs_relogin":false}}}`)
		case raccoon.AuthPrefix + raccoon.DeviceHBPath:
			_, _ = io.WriteString(w, `{"code":0}`)
		case raccoon.DesktopGrantPath, raccoon.MobileGrantPath:
			_, _ = io.WriteString(w, `{"code":0,"data":{"granted":false}}`)
		case raccoon.PointsV2Prefix + raccoon.DailyClaimPreparePath:
			_, _ = io.WriteString(w, `{"code":0,"data":{"claim_token":"ct-1","business_date":"2026-12-13","points":300}}`)
		case raccoon.PointsV2Prefix + raccoon.DailyClaimPath:
			n := submitCount.Add(1)
			if n == 1 {
				w.WriteHeader(400)
				_, _ = io.WriteString(w, `{"code":1000201,"message":"captcha_invalid"}`)
				return
			}
			_, _ = io.WriteString(w, `{"code":0,"data":{"status":"claimed","granted_points":300,"available_points":9900,"expire_at":"2026-12-20T23:59:59+08:00"}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()

	s := newTestServer(t, 0, 1)
	s.Providers = provider.NewRegistry()
	rc := raccoon.New()
	rc.Origin = upstream.URL
	rc.HTTP = upstream.Client()
	if err := s.Providers.Register(rc); err != nil {
		t.Fatal(err)
	}

	cred := mustJSON(map[string]any{
		"access_token":    "test-token",
		"expires_at_unix": time.Now().Add(24 * time.Hour).Unix(),
		"uid":             "u1",
		"phone":           "130****9931",
	})
	raw, _, err := rc.Normalize(cred)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Store.UpsertAccountAndSave(&accounts.Account{
		ID:          "rc-1",
		Name:        "130****9931",
		Provider:    "raccoon",
		Scope:       "cn",
		ExternalID:  "u1",
		Credentials: raw,
		Enabled:     true,
		Source:      "oauth",
		Status:      "ok",
	}, false)
	if err != nil {
		t.Fatal(err)
	}

	// Unauthenticated requests must be rejected.
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodGet, "/admin/claim-verify?ids=rc-1", ""},
		{http.MethodPost, "/admin/api/claim/interactive/prepare", `{"id":"rc-1"}`},
		{http.MethodPost, "/admin/api/claim/interactive/submit", `{"id":"rc-1","claim_token":"ct-1","captcha_param":"p1"}`},
	} {
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for unauthenticated %s %s, got %d", tc.method, tc.path, w.Code)
		}
	}

	wPage := adminProbeRequest(t, s, http.MethodGet, "/admin/claim-verify?ids=rc-1", "")
	if wPage.Code != http.StatusOK {
		t.Fatalf("claim-verify status=%d body=%s", wPage.Code, wPage.Body.String())
	}
	if !strings.Contains(wPage.Header().Get("Content-Security-Policy"), "alicdn.com") {
		t.Fatalf("missing alicdn CSP on claim-verify: %s", wPage.Header().Get("Content-Security-Policy"))
	}

	wPrep := adminProbeRequest(t, s, http.MethodPost, "/admin/api/claim/interactive/prepare", `{"id":"rc-1"}`)
	if wPrep.Code != http.StatusOK {
		t.Fatalf("prepare status=%d body=%s", wPrep.Code, wPrep.Body.String())
	}
	var prepResp struct {
		OK         bool   `json:"ok"`
		ClaimToken string `json:"claim_token"`
		Captcha    struct {
			SceneID string `json:"scene_id"`
			Prefix  string `json:"prefix"`
		} `json:"captcha"`
	}
	if err := json.Unmarshal(wPrep.Body.Bytes(), &prepResp); err != nil || !prepResp.OK || prepResp.ClaimToken != "ct-1" || prepResp.Captcha.SceneID != raccoon.AliyunCaptchaSceneID {
		t.Fatalf("unexpected prepare resp: %s", wPrep.Body.String())
	}

	wSub1 := adminProbeRequest(t, s, http.MethodPost, "/admin/api/claim/interactive/submit", `{"id":"rc-1","claim_token":"ct-1","captcha_param":"p1"}`)
	if wSub1.Code != http.StatusOK {
		t.Fatalf("submit1 status=%d body=%s", wSub1.Code, wSub1.Body.String())
	}
	var sub1 struct {
		OK                   bool `json:"ok"`
		ContinueVerification bool `json:"continue_verification"`
		Code                 int  `json:"code"`
	}
	if err := json.Unmarshal(wSub1.Body.Bytes(), &sub1); err != nil || sub1.OK || !sub1.ContinueVerification || sub1.Code != 1000201 {
		t.Fatalf("expected continue_verification on submit1, got: %s", wSub1.Body.String())
	}

	wSub2 := adminProbeRequest(t, s, http.MethodPost, "/admin/api/claim/interactive/submit", `{"id":"rc-1","claim_token":"ct-1","captcha_param":"p2"}`)
	if wSub2.Code != http.StatusOK {
		t.Fatalf("submit2 status=%d body=%s", wSub2.Code, wSub2.Body.String())
	}
	var sub2 struct {
		OK            bool    `json:"ok"`
		Claimed       bool    `json:"claimed"`
		GrantedPoints float64 `json:"granted_points"`
	}
	if err := json.Unmarshal(wSub2.Body.Bytes(), &sub2); err != nil || !sub2.OK || !sub2.Claimed || sub2.GrantedPoints != 300 {
		t.Fatalf("expected claimed on submit2, got: %s", wSub2.Body.String())
	}

	acct := s.Store.Account("rc-1")
	if acct.LastClaimState != "claimed" || acct.LastClaimDate != claimDateFor(acct, time.Now()) || acct.NextClaimAt != 0 {
		t.Fatalf("expected persisted claimed state, got date=%q state=%q next=%d", acct.LastClaimDate, acct.LastClaimState, acct.NextClaimAt)
	}
}
