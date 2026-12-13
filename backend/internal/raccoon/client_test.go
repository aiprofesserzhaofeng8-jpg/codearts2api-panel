package raccoon

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/provider"
)

func makeTestJWT(claims map[string]any) string {
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	b, _ := json.Marshal(claims)
	pl := base64.RawURLEncoding.EncodeToString(b)
	return hdr + "." + pl + ".sig"
}

func TestNormalizeSupportsMultipleShapes(t *testing.T) {
	c := New()
	jwt := makeTestJWT(map[string]any{
		"exp":  float64(time.Now().Add(24 * time.Hour).Unix()),
		"name": "Raccoon-pu-test",
		"sub":  "pu-test-1",
	})
	raw := json.RawMessage(`{"access":"` + jwt + `","refresh":"rt-1","phone":"13012349931","accountId":"Raccoon-pu-test"}`)
	norm, ident, err := c.Normalize(raw)
	if err != nil {
		t.Fatalf("Normalize failed: %v", err)
	}
	if ident.Name != "130****9931" || !ident.HasRefresh || ident.Scope != "cn" {
		t.Fatalf("unexpected identity: %+v", ident)
	}
	var cred Credentials
	if err := json.Unmarshal(norm, &cred); err != nil {
		t.Fatal(err)
	}
	if cred.ClientDeviceID == "" {
		t.Fatal("expected deterministic client_device_id")
	}
	// Deterministic check
	norm2, _, err := c.Normalize(raw)
	if err != nil {
		t.Fatal(err)
	}
	var cred2 Credentials
	_ = json.Unmarshal(norm2, &cred2)
	if cred.ClientDeviceID != cred2.ClientDeviceID {
		t.Fatalf("client_device_id drifted: %s vs %s", cred.ClientDeviceID, cred2.ClientDeviceID)
	}
}

func TestLoginCallbackExchangeAndConflict(t *testing.T) {
	jwt := makeTestJWT(map[string]any{
		"exp":  float64(time.Now().Add(24 * time.Hour).Unix()),
		"name": "Raccoon-pu-login",
	})
	var exchanges, binds atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case AuthPrefix + LoginCodePath:
			exchanges.Add(1)
			if _, err := io.WriteString(w, `{"code":0,"data":{"access_token":"`+jwt+`","refresh_token":"rt-new"}}`); err != nil {
				t.Errorf("write login response: %v", err)
			}
		case AuthPrefix + UserInfoPath:
			if _, err := io.WriteString(w, `{"code":0,"data":{"uid":"pu-login","phone":"13800138000","trusted_device":{"bound":false}}}`); err != nil {
				t.Errorf("write user_info response: %v", err)
			}
		case AuthPrefix + DeviceBindPath:
			binds.Add(1)
			if _, err := io.WriteString(w, `{"code":0,"data":{"device_id":"dev-bound-1","trusted_device":true}}`); err != nil {
				t.Errorf("write bind response: %v", err)
			}
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	c := New()
	c.Origin = srv.URL
	c.HTTP = srv.Client()

	login, err := c.BeginLogin(context.Background(), "cn")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(login.URL, AuthorizePath) || !strings.Contains(login.URL, "state="+login.State) {
		t.Fatalf("unexpected login URL: %s", login.URL)
	}

	cb := "office-raccoon://auth/callback?code=code-abc&state=" + login.State
	raw1, ready, err := c.CheckCallback(context.Background(), "cn", login.State, cb)
	if err != nil || !ready || len(raw1) == 0 {
		t.Fatalf("CheckCallback failed: ready=%v err=%v", ready, err)
	}
	if exchanges.Load() != 1 || binds.Load() != 1 {
		t.Fatalf("expected 1 exchange & 1 bind, got %d / %d", exchanges.Load(), binds.Load())
	}

	// Re-submitting same callback returns cached result without re-exchanging.
	raw2, ready2, err := c.CheckCallback(context.Background(), "cn", login.State, cb)
	if err != nil || !ready2 || string(raw1) != string(raw2) || exchanges.Load() != 1 {
		t.Fatalf("replay failed: ready=%v err=%v exchanges=%d", ready2, err, exchanges.Load())
	}

	// Submitting different code returns ErrLoginCallbackConflict.
	_, _, err = c.CheckCallback(context.Background(), "cn", login.State, "office-raccoon://auth/callback?code=code-other&state="+login.State)
	if !errors.Is(err, provider.ErrLoginCallbackConflict) {
		t.Fatalf("expected ErrLoginCallbackConflict, got %v", err)
	}

	// Untrusted scheme/host, missing state, wrong state, and raw JSON must be rejected.
	login2, err := c.BeginLogin(context.Background(), "cn")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		"https://evil.example/callback?code=abc&state=" + login2.State,
		"office-raccoon://evil/callback?code=abc&state=" + login2.State,
		"office-raccoon://auth/callback?code=abc",
		"office-raccoon://auth/callback?code=abc&state=wrong-state",
		`{"access_token":"raw-jwt"}`,
	} {
		if _, _, err := c.CheckCallback(context.Background(), "cn", login2.State, bad); err == nil {
			t.Fatalf("expected callback validation error for %q", bad)
		}
	}
}

func TestRefreshRotatesAndPreservesDeviceID(t *testing.T) {
	oldJWT := makeTestJWT(map[string]any{"exp": float64(time.Now().Add(time.Minute).Unix()), "sub": "u1"})
	newJWT := makeTestJWT(map[string]any{"exp": float64(time.Now().Add(24 * time.Hour).Unix()), "sub": "u1"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case AuthPrefix + RefreshPath:
			if _, err := io.WriteString(w, `{"code":0,"data":{"access_token":"`+newJWT+`","refresh_token":"rt-2"}}`); err != nil {
				t.Errorf("write refresh response: %v", err)
			}
		case AuthPrefix + DeviceHBPath:
			if _, err := io.WriteString(w, `{"code":0}`); err != nil {
				t.Errorf("write heartbeat response: %v", err)
			}
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	c := New()
	c.Origin = srv.URL
	c.HTTP = srv.Client()

	raw := json.RawMessage(`{"access_token":"` + oldJWT + `","refresh_token":"rt-1","phone":"130****9931","client_device_id":"fixed-dev-1","device_id":"srv-dev-1"}`)
	out, err := c.Refresh(context.Background(), raw)
	if err != nil {
		t.Fatalf("Refresh failed: %v", err)
	}
	var cred Credentials
	_ = json.Unmarshal(out, &cred)
	if cred.AccessToken != newJWT || cred.RefreshToken != "rt-2" || cred.ClientDeviceID != "fixed-dev-1" || cred.DeviceID != "srv-dev-1" {
		t.Fatalf("unexpected refreshed cred: %+v", cred)
	}
}

func TestModelsThinkingMappingAndChatStream(t *testing.T) {
	jwt := makeTestJWT(map[string]any{"exp": float64(time.Now().Add(24 * time.Hour).Unix()), "sub": "u1"})
	var capturedBody map[string]any
	var capturedHeaders http.Header

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case LLMPrefix + CatalogPath:
			// Synthetic catalog test fixture (not a runtime fallback).
			if _, err := io.WriteString(w, `{
				"code": 0,
				"data": {
					"categories": [{
						"type": "general",
						"models": [
							{
								"name": "sn-qwen4-max",
								"display_name": "Qwen4-Max",
								"visible": true,
								"context_window": 256000,
								"max_tokens": 64000,
								"billing_multiplier": 1,
								"params": {
									"raccoon_thinking": {
										"can_disable": true,
										"levels": ["level_1", "level_3", "level_5"]
									}
								}
							},
							{
								"name": "raccoon-090dd3",
								"display_name": "Raccoon-Work",
								"visible": false,
								"context_window": 1000000,
								"max_tokens": 100000,
								"billing_multiplier": 1
							}
						]
					}]
				}
			}`); err != nil {
				t.Errorf("write catalog: %v", err)
			}
		case LLMPrefix + ChatPath:
			capturedHeaders = r.Header.Clone()
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &capturedBody)
			w.Header().Set("Content-Type", "text/event-stream")
			if _, err := io.WriteString(w, "data: {\"id\":\"chatcmpl-1\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"通\"}}]}\n\n"); err != nil {
				t.Errorf("write chunk 1: %v", err)
			}
			if _, err := io.WriteString(w, "data: {\"id\":\"chatcmpl-1\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":5,\"completion_tokens\":2,\"total_tokens\":7}}\n\n"); err != nil {
				t.Errorf("write chunk 2: %v", err)
			}
			if _, err := io.WriteString(w, "data: [DONE]\n\n"); err != nil {
				t.Errorf("write done: %v", err)
			}
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	c := New()
	c.Origin = srv.URL
	c.HTTP = srv.Client()

	rawCred := json.RawMessage(`{"access_token":"` + jwt + `","uid":"u1"}`)
	models, err := c.Models(context.Background(), rawCred)
	if err != nil {
		t.Fatalf("Models failed: %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("expected 2 models (incl visible=false), got %d", len(models))
	}

	var qwen provider.Model
	for _, m := range models {
		if m.ID == "sn-qwen4-max" {
			qwen = m
		}
	}
	if qwen.Reasoning == nil {
		t.Fatal("missing upstream_declared reasoning on sn-qwen4-max")
	}
	declared := qwen.Reasoning.Controls[provider.ChatProtocol].EffortLevels

	var chunks []string
	err = c.Stream(context.Background(), rawCred, provider.Request{
		Model:            "sn-qwen4-max",
		Body:             []byte(`{"model":"sn-qwen4-max","temperature":0.7,"title":"test-turn","reasoning_effort":"level_3","messages":[{"role":"user","content":"hi"}]}`),
		ReasoningEfforts: declared,
	}, func(b []byte) error {
		chunks = append(chunks, string(b))
		return nil
	})
	if err != nil {
		t.Fatalf("Stream failed: %v", err)
	}
	if len(chunks) == 0 {
		t.Fatal("expected SSE chunks")
	}
	if _, hasTemp := capturedBody["temperature"]; hasTemp {
		t.Fatal("temperature should be stripped")
	}
	if _, hasEffort := capturedBody["reasoning_effort"]; hasEffort {
		t.Fatal("reasoning_effort should be stripped")
	}
	if capturedBody["raccoon_thinking_level"] != "level_3" {
		t.Fatalf("expected raccoon_thinking_level=level_3, got %v", capturedBody["raccoon_thinking_level"])
	}
	if capturedHeaders.Get("X-RACCOON-Title") != "test-turn" || capturedHeaders.Get("X-RACCOON-Call-Kind") != "session_turn" {
		t.Fatalf("missing desktop/raccoon headers: %v", capturedHeaders)
	}
	if capturedHeaders.Get("X-RACCOON-Session-ID") == "" || capturedHeaders.Get("X-RACCOON-Turn-ID") == "" {
		t.Fatalf("missing session/turn headers")
	}
}

func TestChatErrorClassification(t *testing.T) {
	jwt := makeTestJWT(map[string]any{"exp": float64(time.Now().Add(24 * time.Hour).Unix())})
	rawCred := json.RawMessage(`{"access_token":"` + jwt + `"}`)

	cases := []struct {
		name       string
		status     int
		body       string
		wantStatus int
		wantCode   string
		wantFault  bool
		wantRetry  bool
		forbidText string
	}{
		{"restricted_200109", 429, `{"code":200109,"message":"检测到异常调用或非官方客户端访问，账号已临时限制使用"}`, 429, "200109", false, true, "检测到异常调用"},
		{"limiter_200103", 429, `{"code":200103,"message":"limiter_request_error"}`, 429, "200103", false, true, "limiter_request_error"},
		{"quota_14018", 429, `{"code":14018,"message":"积分不足"}`, 429, "point_exhausted", false, true, "积分不足"},
		{"param_500", 500, `{"message":"Unexpected keyword argument 'foo'"}`, 400, "", false, false, "Unexpected keyword argument"},
		{"auth_401", 401, `{"code":200035,"message":"unauthorized"}`, 401, "200035", true, false, "unauthorized"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				if _, err := io.WriteString(w, tc.body); err != nil {
					t.Errorf("write error body: %v", err)
				}
			}))
			defer srv.Close()
			c := New()
			c.Origin = srv.URL
			c.HTTP = srv.Client()
			err := c.Stream(context.Background(), rawCred, provider.Request{
				Model: "sn-glm-5-3",
				Body:  []byte(`{"model":"sn-glm-5-3","messages":[{"role":"user","content":"hi"}]}`),
			}, func([]byte) error { return nil })
			var pe *provider.Error
			if !errors.As(err, &pe) {
				t.Fatalf("expected *provider.Error, got %T: %v", err, err)
			}
			if pe.Status != tc.wantStatus || pe.Code != tc.wantCode || pe.AccountFault != tc.wantFault {
				t.Fatalf("got %+v, want status=%d code=%s fault=%v", pe, tc.wantStatus, tc.wantCode, tc.wantFault)
			}
			if tc.wantRetry && pe.RetryAt <= time.Now().Unix() {
				t.Fatalf("expected future RetryAt, got %d", pe.RetryAt)
			}
			if tc.forbidText != "" && strings.Contains(pe.Message, tc.forbidText) {
				t.Fatalf("raw upstream message leaked into client error: %q", pe.Message)
			}
		})
	}
}

func TestCreditAndDailyRewards(t *testing.T) {
	jwt := makeTestJWT(map[string]any{"exp": float64(time.Now().Add(24 * time.Hour).Unix())})
	rawCred := json.RawMessage(`{"access_token":"` + jwt + `"}`)
	today := time.Now().In(beijingZone).Format("2006-01-02") + "T00:05:00+08:00"
	exp := time.Now().Add(48 * time.Hour).Format(time.RFC3339)

	var grantedToday atomic.Bool
	var hbCalled atomic.Bool
	var mobileCalled atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case PointsV1Prefix + BalancePath:
			if _, err := io.WriteString(w, `{"code":0,"data":{"available_points":1200,"daily_points":900,"reward_points":300,"monthly_points":0,"topup_points":0}}`); err != nil {
				t.Errorf("write balance response: %v", err)
			}
		case PointsV2Prefix + BillsPath:
			if grantedToday.Load() {
				if _, err := io.WriteString(w, `{"code":0,"data":{"items":[{"bill_id":"b1","biz_type":"daily_grant","points":300,"created_at":"`+today+`","expire_at":"`+exp+`"}],"has_more":false}}`); err != nil {
					t.Errorf("write bills response: %v", err)
				}
			} else {
				if _, err := io.WriteString(w, `{"code":0,"data":{"items":[],"has_more":false}}`); err != nil {
					t.Errorf("write empty bills response: %v", err)
				}
			}
		case OfficeV3Prefix + SettingInfoPath:
			if hbCalled.Load() {
				grantedToday.Store(true)
			}
			if _, err := io.WriteString(w, `{"code":0,"data":{"available_points":1500}}`); err != nil {
				t.Errorf("write setting_info response: %v", err)
			}
		case AuthPrefix + UserInfoPath:
			if _, err := io.WriteString(w, `{"code":0,"data":{"uid":"u1","trusted_device":{"bound":true}}}`); err != nil {
				t.Errorf("write user_info response: %v", err)
			}
		case AuthPrefix + DeviceHBPath:
			hbCalled.Store(true)
			if _, err := io.WriteString(w, `{"code":0}`); err != nil {
				t.Errorf("write heartbeat response: %v", err)
			}
		case DesktopGrantPath:
			if _, err := io.WriteString(w, `{"code":0,"data":{"granted":false}}`); err != nil {
				t.Errorf("write desktop grant response: %v", err)
			}
		case MobileGrantPath:
			mobileCalled.Store(true)
			if _, err := io.WriteString(w, `{"code":0,"data":{"granted":true}}`); err != nil {
				t.Errorf("write mobile grant response: %v", err)
			}
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	c := New()
	c.Origin = srv.URL
	c.HTTP = srv.Client()

	rawCredit, err := c.Credit(context.Background(), rawCred)
	if err != nil {
		t.Fatalf("Credit failed: %v", err)
	}
	var ci accounts.CreditInfo
	if err := json.Unmarshal(rawCredit, &ci); err != nil {
		t.Fatal(err)
	}
	if !ci.Available || ci.Remaining != 1200 {
		t.Fatalf("unexpected credit info: %+v", ci)
	}

	st, err := c.DailyStatus(context.Background(), rawCred)
	if err != nil || st.State != "claimable" {
		t.Fatalf("expected claimable, got %+v err=%v", st, err)
	}

	cl, err := c.ClaimDaily(context.Background(), rawCred)
	if err != nil || cl.State != "claimed" || !mobileCalled.Load() {
		t.Fatalf("expected claimed + mobile onboarding, got %+v err=%v mobile=%v", cl, err, mobileCalled.Load())
	}
	if !strings.Contains(cl.Message, "移动端首登奖励 +3000") {
		t.Fatalf("expected mobile grant note in message: %s", cl.Message)
	}
}

func TestDailyPointClaimAndInteractiveFlow(t *testing.T) {
	jwt := makeTestJWT(map[string]any{"exp": float64(time.Now().Add(24 * time.Hour).Unix())})
	rawCred := json.RawMessage(`{"access_token":"` + jwt + `"}`)

	var status atomic.Value
	status.Store("claimable")
	var bareClaimAttempts atomic.Int32
	var submitCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case OfficeV3Prefix + SettingInfoPath:
			_, _ = io.WriteString(w, `{"code":0,"data":{"available_points":9600,"daily_point_claim":{"enabled":true,"status":"`+status.Load().(string)+`","points":300,"business_date_timestamp":1797091200000}}}`)
		case AuthPrefix + UserInfoPath:
			_, _ = io.WriteString(w, `{"code":0,"data":{"uid":"u1","trusted_device":{"bound":true,"needs_bind":false,"needs_relogin":false,"device_bind_state":"bound"}}}`)
		case AuthPrefix + DeviceHBPath:
			_, _ = io.WriteString(w, `{"code":0}`)
		case DesktopGrantPath, MobileGrantPath:
			_, _ = io.WriteString(w, `{"code":0,"data":{"granted":false}}`)
		case PointsV2Prefix + DailyClaimPreparePath:
			_, _ = io.WriteString(w, `{"code":0,"data":{"claim_token":"tok-123","business_date":"2026-12-13","points":300}}`)
		case PointsV2Prefix + DailyClaimPath:
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["captcha_param"] == "" {
				bareClaimAttempts.Add(1)
				w.WriteHeader(400)
				_, _ = io.WriteString(w, `{"code":1000201,"message":"captcha_invalid"}`)
				return
			}
			n := submitCalls.Add(1)
			switch n {
			case 1:
				w.WriteHeader(400)
				_, _ = io.WriteString(w, `{"code":1000201,"message":"raw upstream internal detail should not leak"}`)
			case 2:
				w.WriteHeader(400)
				_, _ = io.WriteString(w, `{"code":1000999,"message":"secret upstream trace"}`)
			default:
				status.Store("claimed")
				_, _ = io.WriteString(w, `{"code":0,"data":{"status":"claimed","granted_points":300,"available_points":9900,"expire_at":"2026-12-20T23:59:59+08:00"}}`)
			}
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	c := New()
	c.Origin = srv.URL
	c.HTTP = srv.Client()

	st, err := c.DailyStatus(context.Background(), rawCred)
	if err != nil || st.State != "claimable" || !st.InteractiveRequired {
		t.Fatalf("expected interactive claimable, got %+v err=%v", st, err)
	}

	cl, err := c.ClaimDaily(context.Background(), rawCred)
	if err != nil || cl.State != "claimable" || !cl.InteractiveRequired || cl.NextClaimAt <= time.Now().Unix() {
		t.Fatalf("expected graceful interactive backoff, got %+v err=%v", cl, err)
	}
	if bareClaimAttempts.Load() != 0 {
		t.Fatalf("ClaimDaily unexpectedly called daily-claim without captcha")
	}

	sess, err := c.PrepareInteractiveClaim(context.Background(), rawCred)
	if err != nil || sess.ClaimToken != "tok-123" || sess.Captcha.SceneID != AliyunCaptchaSceneID || sess.Captcha.Prefix != AliyunCaptchaPrefix {
		t.Fatalf("unexpected prepare session: %+v err=%v", sess, err)
	}

	out1, err := c.SubmitInteractiveClaim(context.Background(), rawCred, sess.ClaimToken, "param-1")
	if err != nil || !out1.NeedCaptchaRetry || out1.Code != 1000201 {
		t.Fatalf("expected NeedCaptchaRetry on 1000201, got %+v err=%v", out1, err)
	}

	// Unknown upstream error code must not leak raw upstream message.
	outErr, err := c.SubmitInteractiveClaim(context.Background(), rawCred, sess.ClaimToken, "param-err")
	if err != nil || outErr.Code != 1000999 || strings.Contains(outErr.Message, "secret upstream trace") {
		t.Fatalf("expected sanitized error without raw upstream text, got %+v err=%v", outErr, err)
	}

	out2, err := c.SubmitInteractiveClaim(context.Background(), rawCred, sess.ClaimToken, "param-2")
	if err != nil || !out2.Claimed || out2.GrantedPoints != 300 || out2.AvailablePoints != 9900 {
		t.Fatalf("expected claimed +300, got %+v err=%v", out2, err)
	}

	st2, err := c.DailyStatus(context.Background(), rawCred)
	if err != nil || st2.State != "already_claimed" {
		t.Fatalf("expected already_claimed, got %+v err=%v", st2, err)
	}
}
