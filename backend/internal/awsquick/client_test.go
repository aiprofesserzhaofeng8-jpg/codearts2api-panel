package awsquick

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"codearts2api/internal/protocol"
	"codearts2api/internal/provider"
	"github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream"
	"github.com/coder/websocket"
)

const testTenant = "https://cell001.dp.appintegrations.us-east-1.prod.plato.ai.aws.dev"

// Drive both callbacks as a browser would. The fixture allows outbound requests
// only to the three expected operations, using synthetic credentials.
func TestStagedSocialLogin(t *testing.T) {
	c := New()
	c.HTTP.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		var result string
		switch r.URL.Host + r.URL.Path {
		case "oidc.us-east-1.amazonaws.com/client/register":
			result = `{"clientId":"client","clientSecret":"secret"}`
		case "oidc.us-east-1.amazonaws.com/token":
			result = `{"accessToken":"token","refreshToken":"refresh","expiresIn":3600}`
		case strings.TrimPrefix(testTenant, "https://") + "/integration/quick-work/user-info":
			if r.Header.Get("Authorization") != "Bearer token" {
				return nil, fmt.Errorf("missing access token")
			}
			result = `{"userInfo":{"userArn":"arn:test:actor","displayName":"demo"}}`
		default:
			return nil, fmt.Errorf("unexpected upstream")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(result))}, nil
	})
	ctx := context.Background()
	login, e := c.BeginLogin(ctx, "global")
	if e != nil {
		t.Fatal(e)
	}
	defer c.ReleaseLogin(login.State)
	origin, _ := url.Parse(login.URL)
	surface := strings.Split(origin.Query().Get("qwSurface"), ":")
	local := "http://127.0.0.1:" + surface[2]
	browser := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(path string, status int) http.Header {
		t.Helper()
		r, e := browser.Get(local + path)
		if e != nil {
			t.Fatal(e)
		}
		defer r.Body.Close()
		if r.StatusCode != status {
			t.Fatalf("%s status %d", strings.Split(path, "?")[0], r.StatusCode)
		}
		return r.Header
	}
	get("/callback?nonce=incorrect", 400)
	q := url.Values{"nonce": {surface[1]}, "issuerUrl": {"https://identitycenter.amazonaws.com/ssoins-fixture"}, "tenantUrl": {testTenant}}
	h := get("/callback?"+q.Encode(), 302)
	auth, _ := url.Parse(h.Get("Location"))
	if auth.Query().Get("code_challenge_method") != "S256" || auth.Query().Get("state") != login.State {
		t.Fatal("missing PKCE or state")
	}
	get("/?code=fake&state=other", 400)
	if _, ok, e := c.CheckLogin(ctx, "global", login.State); e != nil || ok {
		t.Fatal("premature login")
	}
	get("/?code=fake&state="+login.State, 200)
	raw, ok, e := c.CheckLogin(ctx, "global", login.State)
	if !ok || e != nil {
		t.Fatal(e)
	}
	_, identity, e := c.Normalize(raw)
	if e != nil || identity.ID != "arn:test:actor" || !identity.HasRefresh {
		t.Fatal(identity, e)
	}
	c.ReleaseLogin(login.State)
	if _, _, e := c.CheckLogin(ctx, "global", login.State); e == nil {
		t.Fatal("released flow usable")
	}
}
func TestQuickTextStream(t *testing.T) {
	for _, mode := range []string{"fast", "balanced", "smart"} {
		t.Run(mode, func(t *testing.T) { testQuickTextStream(t, mode) })
	}
}
func testQuickTextStream(t *testing.T, mode string) {
	levels := provider.VerifiedReasoning("awsquick/global/" + mode).Controls[provider.ChatProtocol].EffortLevels
	for _, level := range append([]string{""}, levels...) {
		t.Run("effort_"+level, func(t *testing.T) { testQuickEffortStream(t, mode, level) })
	}
}
func testQuickEffortStream(t *testing.T, mode, level string) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	ws := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/streaming/quickwork-chat-bidirectional-stream" || r.Header.Get("Authorization") != "Bearer token" {
			t.Error("incorrect handshake")
			return
		}
		conn, e := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if e != nil {
			return
		}
		defer conn.CloseNow()
		for _, expected := range []string{"session_connect", "federate_status", "session_create", "user_message"} {
			_, b, e := conn.Read(ctx)
			if e != nil {
				t.Error(e)
				return
			}
			var envelope struct{ Payload struct{ Payload []byte } }
			var ev quickEvent
			if json.Unmarshal(b, &envelope) != nil || json.Unmarshal(envelope.Payload.Payload, &ev) != nil || ev.Type != expected {
				t.Error("unexpected outbound envelope")
				return
			}
			if expected == "user_message" {
				var user struct {
					Mode   string  `json:"agent_mode"`
					Effort *string `json:"thinking_effort"`
					Text   string
				}
				if json.Unmarshal(ev.Payload, &user) != nil || (level == "") != (user.Effort == nil) || (user.Effort != nil && *user.Effort != level) || user.Text != "hello" || user.Mode != mode {
					t.Errorf("unexpected user message %+v, want mode %s", user, mode)
					return
				}
			}
		}
		var wire bytes.Buffer
		events := []string{`{"type":"text_delta","payload":{"delta":"ok"}}`, `{"type":"text_complete","payload":{"text":"ok"}}`, `{"type":"turn_usage","payload":{"input_tokens":7,"output_tokens":1}}`}
		if mode == "smart" {
			events = append(events, `{"type":"turn_usage","payload":{"resolved_model_id":"fixture.backend-model"}}`)
		}
		events = append(events, `{"type":"turn_completed","payload":{}}`)
		for _, ev := range events {
			wrapped, _ := json.Marshal(object{"payload": []byte(ev)})
			if e := eventstream.NewEncoder().Encode(&wire, eventstream.Message{Payload: wrapped}); e != nil {
				t.Error(e)
				return
			}
		}
		if e := conn.Write(ctx, websocket.MessageBinary, wire.Bytes()); e != nil {
			t.Error(e)
			return
		}
		_, _, _ = conn.Read(ctx)
	}))
	defer ws.Close()
	mockURL, _ := url.Parse(ws.URL)
	c := New()
	c.HTTP.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		r = r.Clone(r.Context())
		r.URL.Scheme = mockURL.Scheme
		r.URL.Host = mockURL.Host
		r.Host = mockURL.Host
		return http.DefaultTransport.RoundTrip(r)
	})
	raw, _ := json.Marshal(credential{Access: "token", RefreshToken: "refresh", ClientID: "client", Secret: "secret", Actor: "arn:test", Tenant: testTenant, Region: "us-east-1", Expires: time.Now().Unix() + 3600})
	var chunks [][]byte
	request := object{"messages": []object{{"role": "user", "content": "hello"}}}
	if level != "" {
		request["reasoning_effort"] = level
	}
	body, _ := json.Marshal(request)
	e := c.Stream(ctx, raw, provider.Request{Model: mode, Body: body}, func(b []byte) error { chunks = append(chunks, b); return nil })
	if e != nil || len(chunks) != 2 || !bytes.Contains(chunks[0], []byte(`"content":"ok"`)) || !bytes.Contains(chunks[1], []byte(`"total_tokens":8`)) {
		t.Fatalf("chunks %s, error %v", chunks, e)
	}
	full, err := protocol.AggregateSSE(chunks)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range [][]byte{chunks[1], full} {
		var result map[string]json.RawMessage
		if err := json.Unmarshal(b, &result); err != nil {
			t.Fatal(err)
		}
		receipt, present := result["resolved_model_id"]
		if string(result["model"]) != fmt.Sprintf("%q", mode) || present != (mode == "smart") || (present && string(receipt) != `"fixture.backend-model"`) {
			t.Fatalf("mode %s, response %s", mode, b)
		}
	}

}
func TestInvalidMultimodalRequestsAndTenantBinding(t *testing.T) {
	for _, s := range []string{testTenant + ".example.org", testTenant + ":443", testTenant + "/credentials", "https://localhost", testTenant + "?token=test"} {
		if validTenant(s) {
			t.Error("unsafe tenant", s)
		}
	}
	for _, s := range []string{`{"messages":[{"role":"tool","content":"ok"}]}`, `{"messages":[{"role":"user","content":[{"type":"image_url"}]}]}`, `{"messages":[{"role":"user","content":"ok"}],"tools":[{}]}`} {
		if _, e := parseInput([]byte(s)); e == nil {
			t.Error("unsupported request accepted")
		}
	}
}
