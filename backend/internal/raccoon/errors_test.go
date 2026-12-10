package raccoon

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"codearts2api/internal/provider"
)

func TestIsParamErrorFixtures(t *testing.T) {
	jwt := makeTestJWT(map[string]any{"exp": float64(time.Now().Add(24 * time.Hour).Unix())})
	rawCred := json.RawMessage(`{"access_token":"` + jwt + `"}`)

	cases := []struct {
		name       string
		status     int
		body       string
		wantStatus int
		wantCode   string
		forbidText string
	}{
		{
			// Explicit business code takes priority over text matching.
			name:       "code_invalid_parameter",
			status:     500,
			body:       `{"code":"invalid_parameter","message":"internal backend validator detail"}`,
			wantStatus: 400,
			wantCode:   "invalid_parameter",
			forbidText: "internal backend validator detail",
		},
		{
			// Explicit OpenAI-style business code nested in error object.
			name:       "code_invalid_request_error",
			status:     500,
			body:       `{"error":{"code":"invalid_request_error","message":"internal schema detail"}}`,
			wantStatus: 400,
			wantCode:   "invalid_request_error",
			forbidText: "internal schema detail",
		},
		{
			// Explicit invalid_argument business code.
			name:       "code_invalid_argument",
			status:     500,
			body:       `{"code":"INVALID_ARGUMENT","message":"argument mismatch"}`,
			wantStatus: 400,
			wantCode:   "INVALID_ARGUMENT",
			forbidText: "argument mismatch",
		},
		{
			// Source: rsfree/xhx2api internal/upstream/client.go (sanitized):
			// upstream returns HTTP 500 Python TypeError when an unexpected field like "title" is sent in body.
			name:       "fallback_unexpected_keyword_argument",
			status:     500,
			body:       `{"error":{"message":"ChatCompletion.create() got an unexpected keyword argument 'title'"}}`,
			wantStatus: 400,
			forbidText: "unexpected keyword argument",
		},
		{
			// Source: rsfree/xhx2api paramErrorSignal (sanitized gateway/validation error shape).
			name:       "fallback_invalid_parameter",
			status:     500,
			body:       `{"message":"invalid parameter: temperature must be omitted"}`,
			wantStatus: 400,
			forbidText: "temperature must be omitted",
		},
		{
			// Source: rsfree/xhx2api paramErrorSignal (sanitized gateway/validation error shape).
			name:       "fallback_unsupported_parameter",
			status:     500,
			body:       `{"error":{"message":"unsupported parameter: reasoning_effort"}}`,
			wantStatus: 400,
			forbidText: "unsupported parameter",
		},
		{
			// Source: rsfree/xhx2api paramErrorSignal (sanitized Pydantic v1 extra="forbid" error shape).
			name:       "fallback_extra_fields_not_permitted",
			status:     500,
			body:       `{"detail":[{"loc":["body","user_report"],"msg":"extra fields not permitted","type":"value_error.extra"}]}`,
			wantStatus: 400,
			forbidText: "extra fields not permitted",
		},
		{
			// Source: rsfree/xhx2api paramErrorSignal (sanitized JSON body validation error shape).
			name:       "fallback_invalid_request_body",
			status:     500,
			body:       `{"message":"invalid request body: messages cannot be empty"}`,
			wantStatus: 400,
			forbidText: "invalid request body",
		},
		{
			// Negative case: ordinary upstream 500 must NOT be downgraded to 400.
			name:       "ordinary_500_stays_500",
			status:     500,
			body:       `{"code":500001,"message":"internal upstream worker crash"}`,
			wantStatus: 500,
			wantCode:   "500001",
			forbidText: "internal upstream worker crash",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				if _, err := io.WriteString(w, tc.body); err != nil {
					t.Errorf("write error fixture: %v", err)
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
			if pe.Status != tc.wantStatus || pe.Code != tc.wantCode || pe.AccountFault || pe.ContentBlocked {
				t.Fatalf("got %+v, want status=%d code=%q non-fault non-blocked", pe, tc.wantStatus, tc.wantCode)
			}
			if tc.forbidText != "" && strings.Contains(pe.Message, tc.forbidText) {
				t.Fatalf("raw upstream message leaked: %q", pe.Message)
			}
			if tc.wantCode != "" && !strings.Contains(pe.Message, tc.wantCode) {
				t.Fatalf("expected business code %q in message %q", tc.wantCode, pe.Message)
			}
		})
	}
}

func TestRawTextNeverSetsContentBlockedOrLeaksMessage(t *testing.T) {
	jwt := makeTestJWT(map[string]any{"exp": float64(time.Now().Add(24 * time.Hour).Unix())})
	rawCred := json.RawMessage(`{"access_token":"` + jwt + `"}`)

	samples := []struct {
		name   string
		status int
		body   string
		secret string
	}{
		{"word_blocked", 502, `{"code":50012,"message":"downstream proxy blocked connection"}`, "downstream proxy blocked"},
		{"word_violation", 400, `{"code":40012,"message":"schema violation in internal node"}`, "schema violation"},
		{"word_weigui", 400, `{"code":40013,"message":"存在违规字段名称"}`, "存在违规字段名称"},
		{"word_mingan", 500, `{"code":50014,"message":"包含敏感调试上下文"}`, "包含敏感调试上下文"},
	}

	for _, tc := range samples {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				if _, err := io.WriteString(w, tc.body); err != nil {
					t.Errorf("write body: %v", err)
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
			if pe.ContentBlocked {
				t.Fatalf("raw text must not set ContentBlocked: %+v", pe)
			}
			if strings.Contains(pe.Message, tc.secret) {
				t.Fatalf("raw upstream message leaked: %q", pe.Message)
			}
		})
	}
}

func TestAuthLoginRefreshDoNotLeakRawUpstreamMessage(t *testing.T) {
	const rawSecret = "internal-upstream-stack-detail"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case AuthPrefix + UserInfoPath:
			if _, err := io.WriteString(w, `{"code":200099,"message":"`+rawSecret+`"}`); err != nil {
				t.Errorf("write user_info: %v", err)
			}
		case AuthPrefix + LoginCodePath:
			w.WriteHeader(http.StatusBadRequest)
			if _, err := io.WriteString(w, `{"code":200088,"message":"`+rawSecret+`"}`); err != nil {
				t.Errorf("write login: %v", err)
			}
		case AuthPrefix + RefreshPath:
			w.WriteHeader(http.StatusBadRequest)
			if _, err := io.WriteString(w, `{"code":200003,"message":"`+rawSecret+`"}`); err != nil {
				t.Errorf("write refresh: %v", err)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := New()
	c.Origin = srv.URL
	c.HTTP = srv.Client()

	if _, err := c.fetchUserInfo(context.Background(), Credentials{AccessToken: "tok"}); err == nil || strings.Contains(err.Error(), rawSecret) || !strings.Contains(err.Error(), "200099") {
		t.Fatalf("unexpected user_info error: %v", err)
	}
	if _, err := c.exchangeAuthCode(context.Background(), "code-1"); err == nil || strings.Contains(err.Error(), rawSecret) || !strings.Contains(err.Error(), "200088") {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, _, err := c.callRefresh(context.Background(), AuthPrefix+RefreshPath, Credentials{RefreshToken: "rt-1"}); err == nil || strings.Contains(err.Error(), rawSecret) || !strings.Contains(err.Error(), "200003") {
		t.Fatalf("unexpected refresh error: %v", err)
	}
}
