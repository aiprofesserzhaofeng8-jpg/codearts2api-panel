package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"codearts2api/internal/access"
	"codearts2api/internal/config"
	"codearts2api/internal/custom"
	"codearts2api/internal/provider"
	"codearts2api/internal/storage"
)

type localChannel struct {
	*custom.Client
	checks, chats atomic.Int32
}

func (f *localChannel) Models(_ context.Context, raw json.RawMessage) ([]provider.Model, error) {
	f.checks.Add(1)
	if strings.Contains(string(raw), "bad-key") {
		return nil, &provider.Error{Status: 401, Message: "bad-key"}
	}
	_, id, err := f.Normalize(raw)
	if err != nil {
		return nil, err
	}
	return []provider.Model{{ID: provider.ModelID(provider.Custom, id.Scope, "org/foo"), UpstreamID: "org/foo", Name: "org/foo", Provider: provider.Custom, Scope: id.Scope, StreamOnly: true, SupportedProtocols: []provider.Protocol{provider.ChatProtocol}}}, nil
}
func (f *localChannel) Stream(_ context.Context, raw json.RawMessage, r provider.Request, emit func([]byte) error) error {
	f.chats.Add(1)
	if r.Model != "org/foo" || f.ChannelBase(raw) != "https://example.com/v1" {
		return fmt.Errorf("unexpected destination or model")
	}
	return emit([]byte(`{"id":"test-id","model":"org/foo","choices":[{"index":0,"delta":{"role":"assistant","content":"fixture-response"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":2,"total_tokens":7}}`))
}

func channelServer(t *testing.T) (*Server, *localChannel) {
	t.Helper()
	st, err := openTestState(t, filepath.Join(t.TempDir(), "state.json"), "channel fixture")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateSettings(func(c *storage.Settings) {
		c.AdminPassword = providerAdminHash(t)
		c.RateLimitEnabled = false
		c.MaxRetries = 1
	}); err != nil {
		t.Fatal(err)
	}
	s := newConfiguredServer(st)
	f := &localChannel{Client: custom.New()}
	if err := s.Providers.Register(f); err != nil {
		t.Fatal(err)
	}
	markModelsFresh(s)
	return s, f
}

const channelPath = "/admin/api/accounts/channel"
const createChannel = `{"name":"R&D","api_key":"fixture-secret","base_url":"https://example.com/v1/","direct":true}`

type channelResult struct {
	ID      string `json:"account_id"`
	Preview string `json:"preview_id"`
}

func addChannel(t *testing.T, s *Server, admin *http.Cookie) channelResult {
	t.Helper()
	w := userHTTP(s, admin, "POST", channelPath, createChannel)
	var v channelResult
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || v.ID == "" || v.Preview == "" || strings.Contains(w.Body.String(), "fixture-secret") {
		t.Fatal("create", w.Code, w.Body.String())
	}
	return v
}
func TestChannelPrivatePreview(t *testing.T) {
	s, f := channelServer(t)
	admin := adminTestCookie(s, "admin-fixture")
	g, err := s.Store.SaveUnifiedGroup(storage.AccountGroup{Name: "test", AccountIDs: []string{}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	createTestUser(t, s, "member", g.ID)
	if w := userHTTP(s, loginTestUser(t, s, "member"), "POST", channelPath, createChannel); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := userHTTP(s, nil, "POST", channelPath, createChannel); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if f.checks.Load() != 0 {
		t.Fatal("unauthorized network operation")
	}
	if w := userHTTP(s, admin, "POST", channelPath, strings.Replace(createChannel, "fixture-secret", "bad-key", 1)); w.Code != 502 || strings.Contains(w.Body.String(), "bad-key") || len(s.Store.Accounts()) != 0 {
		t.Fatal(w.Code, w.Body)
	}
	v := addChannel(t, s, admin)
	path := "/admin/api/accounts/models?id=" + v.ID
	if len(s.Store.PublishedModels()) != 0 {
		t.Fatal("published on create")
	}
	save := func(cookie *http.Cookie, want int) {
		t.Helper()
		w := userHTTP(s, cookie, "POST", path+"&action=save", fmt.Sprintf(`{"preview_id":%q}`, v.Preview))
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	save(adminTestCookie(s, "admin-fixture"), 409)
	if w := userHTTP(s, admin, "POST", path, ""); w.Code != 400 {
		t.Fatal(w.Code)
	}
	save(admin, 200)
	save(admin, 409)
	if f.checks.Load() != 2 || len(s.Store.PublishedModels()) != 1 || f.chats.Load() != 0 {
		t.Fatal("unexpected upstream or publication")
	}
	if w := userHTTP(s, admin, "GET", "/admin/api/state", ""); w.Code != 200 || strings.Contains(w.Body.String(), "fixture-secret") || !strings.Contains(w.Body.String(), "custom/"+v.ID+"/org/foo") {
		t.Fatal("missing admin source or key leaked", w.Code)
	}
	preview := func() {
		w := userHTTP(s, admin, "POST", path+"&action=preview", "")
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil {
			t.Fatal(w.Code)
		}
	}
	preview()
	p, _ := s.modelPreviews.Load(v.ID)
	p.(*modelPreview).expires = time.Now().Add(-time.Minute)
	save(admin, 409)
	preview()
	for _, tc := range []struct {
		body string
		want int
	}{
		{`"api_key":"bad-key"`, 502},
		{`"base_url":"https://alt.example.com","api_key":"new-key"`, 400},
		{`"api_key":"new-key"`, 200},
	} {
		w := userHTTP(s, admin, "POST", channelPath, fmt.Sprintf(`{"id":%q,"direct":true,%s}`, v.ID, tc.body))
		if w.Code != tc.want || strings.Contains(w.Body.String(), "new-key") {
			t.Fatal("rotate", w.Code, w.Body)
		}
	}
	save(admin, 409)
	if f.chats.Load() != 0 || !strings.Contains(string(s.Store.Account(v.ID).Credentials), "new-key") {
		t.Fatal("unexpected chat or key")
	}
}

func TestChannelAuthorizedCompletion(t *testing.T) {
	s, f := channelServer(t)
	admin := adminTestCookie(s, "admin-fixture")
	v := addChannel(t, s, admin)
	w := userHTTP(s, admin, "POST", "/admin/api/accounts/models?id="+v.ID+"&action=save", fmt.Sprintf(`{"preview_id":%q}`, v.Preview))
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	raw := "custom/" + v.ID + "/org/foo"
	m, err := s.UnifiedModels.Save(config.UnifiedModel{Name: "research-chat", Enabled: true, Sources: []config.ModelSource{{ID: raw, Enabled: true}}}, nil, 0, s.Store.UnifiedSnapshot().Revision)
	if err != nil {
		t.Fatal(err)
	}
	g, err := s.Store.SaveUnifiedGroup(storage.AccountGroup{Name: "research", AccountIDs: []string{v.ID}, UnifiedModels: []access.UnifiedGrant{{ModelID: m.ID, Visible: true, Callable: true, SourceMode: "selected", SourceIDs: []string{raw}}}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	k, err := s.Store.AddKeyInGroupAndSave("research", g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Store.SetKeyBudgetAndSave(k.Key, storage.KeyBudget{MaxRequests: 2}, false); err != nil {
		t.Fatal(err)
	}
	for _, stream := range []bool{false, true} {
		w = responseRequest(s, k.Key, "/v1/chat/completions", fmt.Sprintf(`{"model":"research-chat","messages":[{"role":"user","content":"fixture"}],"stream":%t}`, stream))
		if w.Code != 200 || !strings.Contains(w.Body.String(), "fixture-response") || strings.Contains(w.Body.String(), "fixture-secret") {
			t.Fatal(w.Code, w.Body)
		}
	}
	for _, name := range []string{raw, "org/foo"} {
		w = responseRequest(s, k.Key, "/v1/chat/completions", fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"fixture"}]}`, name))
		if w.Code == 200 {
			t.Fatal("raw allowed", name)
		}
	}
	if over := responseRequest(s, k.Key, "/v1/chat/completions", `{"model":"research-chat","messages":[{"role":"user","content":"fixture"}]}`); over.Code != 402 {
		t.Fatal("quota", over.Code, over.Body)
	}
	if f.chats.Load() != 2 || f.checks.Load() != 1 {
		t.Fatal(f.chats.Load(), f.checks.Load())
	}
}
