package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"codearts2api/internal/access"
	"codearts2api/internal/storage"
)

const channelsPath = "/admin/api/channels"

func TestChannelSetupAndProbe(t *testing.T) {
	s, f := channelServer(t)
	admin := adminTestCookie(s, "admin-fixture")
	send := func(path, body string, status int) string {
		t.Helper()
		w := userHTTP(s, admin, "POST", path, body)
		if w.Code != status || strings.Contains(w.Body.String(), "fixture-secret") || strings.Contains(w.Body.String(), "fixture-response") {
			t.Fatalf("%s: got %d want %d", path, w.Code, status)
		}
		return w.Body.String()
	}
	g := s.Store.CanonicalGroups()[0]
	createTestUser(t, s, "member", g.ID)
	user := loginTestUser(t, s, "member")
	for _, p := range []string{channelsPath, channelsPath + "/preview", channelsPath + "/test"} {
		if userHTTP(s, user, "POST", p, createChannel).Code != 403 || userHTTP(s, nil, "POST", p, createChannel).Code != 401 {
			t.Fatal("admin guard", p)
		}
	}
	if userHTTP(s, user, "GET", channelsPath, "").Code != 403 {
		t.Fatal("channel list exposed")
	}
	if body := send(channelsPath+"/preview", createChannel, 200); !strings.Contains(body, "org/foo") || len(s.Store.Accounts()) != 0 {
		t.Fatal("preview persisted")
	}
	if f.checks.Load() != 1 || f.chats.Load() != 0 {
		t.Fatal("unexpected upstream")
	}
	rev := s.Store.UnifiedSnapshot().Revision
	body := fmt.Sprintf(`%s,"revision":%d,"groups":[],"new_group":"research","mappings":[{"model":"org/foo","public":"research-chat"}]}`, strings.TrimSuffix(createChannel, "}"), rev)
	send(channelsPath, strings.Replace(body, "org/foo", "../no", 1), 400)
	send(channelsPath, strings.Replace(body, "https://example.com", "http://127.0.0.1", 1), 400)
	send(channelsPath, strings.Replace(body, "research-chat", "bad/name", 1), 400)
	send(channelsPath, strings.Replace(body, `"direct":true`, `"direct":false`, 1), 400)
	if len(s.Store.Accounts()) != 0 {
		t.Fatal("invalid channel committed")
	}
	var result channelResult
	if json.Unmarshal([]byte(send(channelsPath, body, 200)), &result) != nil || result.ID == "" {
		t.Fatal("no id")
	}
	send(channelsPath, body, 409)
	send(channelsPath, strings.Replace(body, fmt.Sprintf(`"revision":%d`, rev), fmt.Sprintf(`"revision":%d`, s.Store.UnifiedSnapshot().Revision), 1), 409)
	if len(s.Store.Accounts()) != 1 || f.checks.Load() != 1 || f.chats.Load() != 0 {
		t.Fatal("duplicate or remote call")
	}
	w := userHTTP(s, admin, "GET", channelsPath, "")
	if w.Code != 200 || strings.Contains(w.Body.String(), "fixture-secret") || !strings.Contains(w.Body.String(), "research-chat") || !strings.Contains(w.Body.String(), "org/foo") {
		t.Fatal("channel summary")
	}
	probe := fmt.Sprintf(`{"id":%q,"model":"org/foo","confirm":true}`, result.ID)
	send(channelsPath+"/test", strings.Replace(probe, "true", "false", 1), 400)
	send(channelsPath+"/test", strings.Replace(probe, "org/foo", "org/other", 1), 409)
	send(channelsPath+"/test", probe, 200)
	if f.chats.Load() != 1 {
		t.Fatal("probe repeated")
	}
	chat := func(id string) int {
		key, err := s.Store.AddKeyInGroupAndSave("test", id)
		if err != nil {
			t.Fatal(err)
		}
		return responseRequest(s, key.Key, "/v1/chat/completions", `{"model":"research-chat","messages":[{"role":"user","content":"hello"}]}`).Code
	}
	groups := s.Store.CanonicalGroups()
	if chat(g.ID) == 200 || chat(groups[len(groups)-1].ID) != 200 || f.chats.Load() != 2 {
		t.Fatal("isolation or mapped inference")
	}
	s.Store.SetAccountEnabled(result.ID, false)
	send(channelsPath+"/test", probe, 409)
	if f.chats.Load() != 2 {
		t.Fatal("disabled channel probed")
	}
}

func TestChannelWithoutDirectory(t *testing.T) {
	s, f := channelServer(t)
	admin := adminTestCookie(s, "admin-fixture")
	g, err := s.Store.SaveUnifiedGroup(storage.AccountGroup{Name: "restricted", AllowlistEnabled: true}, 0)
	if err != nil {
		t.Fatal(err)
	}
	revision := s.Store.UnifiedSnapshot().Revision
	body := fmt.Sprintf(`{"name":"manual","base_url":"https://example.com/v1","api_key":"no-models","direct":true,"revision":%d,"mappings":[{"model":"org/foo","public":"manual-chat"}],"groups":[{"id":%q,"revision":%d}]}`, revision, g.ID, g.Revision)
	if w := userHTTP(s, admin, "POST", channelsPath, body); w.Code != 200 {
		t.Fatal(w.Code)
	}
	a := s.Store.Accounts()[0]
	change := fmt.Sprintf(`{"id":%q,"direct":true,"skip_discovery":true,"api_key":"replacement-key"}`, a.ID)
	if userHTTP(s, admin, "POST", channelPath, strings.Replace(change, `"direct":true`, `"direct":true,"base_url":"https://second.example.com/v1"`, 1)).Code != 400 {
		t.Fatal("rotated to another host")
	}
	if w := userHTTP(s, admin, "POST", channelPath, change); w.Code != 200 || strings.Contains(w.Body.String(), "replacement-key") || !strings.Contains(string(s.Store.Account(a.ID).Credentials), "replacement-key") {
		t.Fatal("explicit rotation without discovery failed")
	}
	k, err := s.Store.AddKeyInGroupAndSave("test", g.ID)
	if err != nil {
		t.Fatal(err)
	}
	w := responseRequest(s, k.Key, "/v1/chat/completions", `{"model":"manual-chat","messages":[{"role":"user","content":"hello"}]}`)
	if w.Code != 200 || f.checks.Load() != 0 || f.chats.Load() != 1 {
		t.Fatal(w.Code, "unexpected discovery or call count")
	}
}

func TestChannelRejectOfflineRotationBeforeSetup(t *testing.T) {
	s, f := channelServer(t)
	admin := adminTestCookie(s, "admin-fixture")
	a := addChannel(t, s, admin)
	change := fmt.Sprintf(`{"id":%q,"direct":true,"skip_discovery":true,"api_key":"another-key"}`, a.ID)
	if w := userHTTP(s, admin, "POST", channelPath, change); w.Code != 409 || f.checks.Load() != 1 || strings.Contains(string(s.Store.Account(a.ID).Credentials), "another-key") {
		t.Fatal("unconfigured channel accepted a key without discovery")
	}
}

func TestChannelBatchAdmission(t *testing.T) {
	s, f := channelServer(t)
	admin := adminTestCookie(s, "admin-fixture")
	g, err := s.Store.SaveUnifiedGroup(storage.AccountGroup{Name: "keys", AllowlistEnabled: true}, 0)
	if err != nil {
		t.Fatal(err)
	}
	save := func(keys []string, want int) []string {
		t.Helper()
		extra, _ := json.Marshal(keys)
		body := fmt.Sprintf(`%s,"additional_keys":%s,"revision":%d,"groups":[{"id":%q,"revision":%d}],"mappings":[{"model":"org/foo","public":"batch-chat"}]}`, strings.TrimSuffix(createChannel, "}"), extra, s.Store.UnifiedSnapshot().Revision, g.ID, g.Revision)
		w := userHTTP(s, admin, "POST", channelsPath, body)
		if w.Code != want || strings.Contains(w.Body.String(), "secret") {
			t.Fatal("batch", w.Code)
		}
		if want != 200 {
			return nil
		}
		var result struct {
			IDs []string `json:"account_ids"`
		}
		if json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.IDs) != len(keys)+1 {
			t.Fatal("missing batch IDs")
		}
		return result.IDs
	}
	save([]string{"fixture-secret"}, 400)
	save([]string{"second-secret", "has space"}, 400)
	save(make([]string, 16), 400)
	if len(s.Store.Accounts()) != 0 || len(s.Store.PublishedModels()) != 0 {
		t.Fatal("partial save")
	}
	ids := save([]string{"second-secret"}, 200)
	if f.checks.Load() != 0 || f.chats.Load() != 0 {
		t.Fatal("unexpected calls")
	}
	if w := userHTTP(s, admin, "GET", channelsPath, ""); strings.Contains(w.Body.String(), "secret") {
		t.Fatal("disclosed key")
	}
	k, err := s.Store.AddKeyInGroupAndSave("fixture", g.ID)
	if err != nil {
		t.Fatal(err)
	}
	snap := s.Store.UnifiedSnapshot()
	model := snap.Models[len(snap.Models)-1]
	sel := access.UnifiedSelection{ID: model.ID, Revision: model.Revision, RoutingRevision: snap.Revision}
	sources := []string{model.Sources[0].ID, model.Sources[1].ID}
	acquire := func(session string, blocked map[string]bool) string {
		t.Helper()
		a, m, release, e := s.Store.AcquireUnifiedAccount(session, model.Name, sources, blocked, k.Key, sel)
		if e != nil || a == nil || m != "custom/"+a.ID+"/org/foo" {
			t.Fatal("incorrect selection", e)
		}
		release()
		release()
		return a.ID
	}
	if err = s.Store.UpdateSettings(func(c *storage.Settings) { c.Pool.Strategy = "round_robin" }); err != nil {
		t.Fatal(err)
	}
	first := acquire("", nil)
	second := acquire("", nil)
	if first == second || acquire("", nil) != first || acquire("", map[string]bool{first: true}) != second {
		t.Fatal("round robin / exclusion")
	}
	sticky := acquire("same-session", nil)
	if acquire("same-session", nil) != sticky {
		t.Fatal("lost sticky lease")
	}
	if !s.Store.SetAccountEnabled(sticky, false) || acquire("same-session", nil) == sticky {
		t.Fatal("disabled member used")
	}
	change := fmt.Sprintf(`{"id":%q,"direct":true,"skip_discovery":true,"api_key":"new-secret"}`, ids[0])
	if userHTTP(s, admin, "POST", channelPath, change).Code != 200 || !strings.Contains(string(s.Store.Account(ids[1]).Credentials), "second-secret") {
		t.Fatal("rotation damaged sibling")
	}
	if err = s.Store.SetKeyBudgetAndSave(k.Key, storage.KeyBudget{MaxRequests: 1}, false); err != nil {
		t.Fatal(err)
	}
	for _, status := range []int{200, 402} {
		w := responseRequest(s, k.Key, "/v1/chat/completions", `{"model":"batch-chat","messages":[{"role":"user","content":"hello"}]}`)
		if w.Code != status {
			t.Fatal("shared budget", w.Code)
		}
	}
	if f.chats.Load() != 1 {
		t.Fatal("duplicated metered attempt")
	}
}
