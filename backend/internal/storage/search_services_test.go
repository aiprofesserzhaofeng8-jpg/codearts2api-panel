package storage

import (
	"codearts2api/internal/config"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExternalSearchGrantsAndSettlement(t *testing.T) {
	s, u, k := userFixture(t, KeyBudget{MaxUSD: 1, MaxRequests: 3})
	enableTestWallet(t, s, u, "2")
	initial, _ := s.User(u.ID)
	rev := func() uint64 { return s.SearchCatalog().Revision }
	add := func(name string) string {
		engine, key, on := "deepseek", "fixture-"+name, true
		id, err := s.SaveSearchService("", SearchServicePatch{Name: &name, Provider: &engine, APIKey: &key}, rev())
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.SaveSearchService(id, SearchServicePatch{Enabled: &on}, rev()); err != nil {
			t.Fatal(err)
		}
		return id
	}
	a, b := add("one"), add("two")
	if err := s.SetDefaultSearchService(b, rev()); err != nil {
		t.Fatal(err)
	}
	var g AccountGroup
	for _, group := range s.CanonicalGroups() {
		if group.ID == u.GroupID {
			g = group
		}
	}
	g.SearchServiceIDs = []string{a}
	g.AccountIDs = []string{}
	g, err := s.SaveUnifiedGroup(g, g.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.BeginExternalSearch(k.Key, ""); err == nil {
		t.Fatal("unauthorized default accepted")
	}
	if err := s.SetDefaultSearchService(a, rev()); err != nil {
		t.Fatal(err)
	}
	for _, requested := range []string{a, ""} {
		service, release, err := s.BeginExternalSearch(k.Key, requested)
		if err != nil || service.ID != a || service.APIKey != "fixture-one" {
			t.Fatal("wrong service", err)
		}
		if err := s.Record(LogEntry{Time: time.Now().Unix(), Status: 200, RequestID: "fixture", Attempts: 1, UserID: u.ID, RequestKind: "search", SearchServiceID: a}, 0, k.Key); err != nil {
			t.Fatal(err)
		}
		release()
		release()
	}
	got, _ := s.User(u.ID)
	if got.Wallet.Balance != initial.Wallet.Balance {
		t.Fatal("wallet charged for external search")
	}
	if got.BudgetUsage.Requests != 2 || got.BudgetUsage.Incomplete || got.Wallet.ReviewRequired || got.BudgetUsage.USD != 0 {
		t.Fatal("search modified model accounting", got.BudgetUsage)
	}
	_, release, err := s.BeginExternalSearch(k.Key, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.BeginExternalSearch(k.Key, a); err == nil {
		t.Fatal("oversubscribed request budget")
	}
	release()
	if err = s.DeleteSearchService(a, rev()-1); err == nil {
		t.Fatal("stale deletion")
	}
	if err = s.DeleteSearchService(a, rev()); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveUnifiedGroup(g, g.Revision); err == nil {
		t.Fatal("stale grant revived")
	}
	reopen, err := Open(s.path)
	if err != nil {
		t.Fatal(err)
	}
	c := reopen.SearchCatalog()
	if c.DefaultID != "" || len(c.Services) != 1 || c.Services[0].ID != b {
		t.Fatal("incorrect catalog after restart")
	}
	for _, group := range reopen.CanonicalGroups() {
		if len(group.SearchServiceIDs) > 0 {
			t.Fatal("dangling group reference")
		}
	}
	if _, _, err = reopen.BeginExternalSearch(k.Key, ""); err == nil {
		t.Fatal("missing default allowed")
	}
}
func TestSearchServiceRollbackAndCredentials(t *testing.T) {
	s, _, _ := userFixture(t, KeyBudget{})
	name, engine, key := "first", "deepseek", "test-secret"
	rev := func() uint64 { return s.SearchCatalog().Revision }
	id, err := s.SaveSearchService("", SearchServicePatch{Name: &name, Provider: &engine, APIKey: &key}, rev())
	if err != nil {
		t.Fatal(err)
	}
	empty, on := "", true
	if _, err = s.SaveSearchService(id, SearchServicePatch{APIKey: &empty, Enabled: &on}, rev()); err != nil {
		t.Fatal(err)
	}
	if s.SearchCatalog().Services[0].APIKey != key {
		t.Fatal("blank patch erased key")
	}
	if _, err = s.SaveSearchService(id, SearchServicePatch{ClearKey: true}, rev()); err == nil {
		t.Fatal("cleared enabled key")
	}
	newer := "new-test-secret"
	if _, err = s.SaveSearchService(id, SearchServicePatch{APIKey: &newer}, rev()); err != nil {
		t.Fatal(err)
	}
	before := rev()
	original := s.path
	s.path = filepath.Join(t.TempDir(), "file", "bad")
	if err = os.WriteFile(filepath.Dir(s.path), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteSearchService(id, before); err == nil || rev() != before || s.SearchCatalog().Services[0].APIKey != newer {
		t.Fatal("failed transaction mutated catalog")
	}
	s.path = original
	off := false
	if _, err = s.SaveSearchService(id, SearchServicePatch{Enabled: &off, ClearKey: true}, rev()); err != nil {
		t.Fatal(err)
	}
	if s.SearchCatalog().Services[0].APIKey != "" {
		t.Fatal("secret not erased")
	}
	unsupported := "unknown-provider"
	if _, err = s.SaveSearchService("", SearchServicePatch{Name: &name, Provider: &unsupported}, rev()); err == nil || strings.Contains(err.Error(), newer) {
		t.Fatal("invalid provider accepted")
	}
}

func TestSearchPoolReservationsAndEligibility(t *testing.T) {
	s, _, key := userFixture(t, KeyBudget{})
	rev := func() uint64 { return s.SearchCatalog().Revision }
	name, secret, on, limit := "exa", "fixture", true, int64(1)
	id, err := s.SaveSearchService("", SearchServicePatch{Name: &name, Provider: &name, APIKey: &secret, Quota: &limit}, rev())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveSearchService(id, SearchServicePatch{Enabled: &on}, rev()); err != nil {
		t.Fatal(err)
	}
	if err = s.SetDefaultSearchService(AutomaticSearch, rev()); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.ReserveSearchAttempt(key.Key, "", nil, false); err == nil {
		t.Fatal("used unauthorized service")
	}
	for _, g := range s.CanonicalGroups() {
		if g.ID == key.GroupID {
			g.SearchServiceIDs = []string{id}
			if _, err = s.SaveUnifiedGroup(g, g.Revision); err != nil {
				t.Fatal(err)
			}
		}
	}
	reservations := make(chan SearchService, 2)
	for range 2 {
		go func() { v, _, _ := s.ReserveSearchAttempt(key.Key, "", nil, false); reservations <- v }()
	}
	a, b := <-reservations, <-reservations
	if (a.ID == "") == (b.ID == "") {
		t.Fatal("last slot not reserved exactly once")
	}
	if a.ID == "" {
		a = b
	}
	reopened, err := Open(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = reopened.ReserveSearchAttempt(key.Key, "", nil, false); err == nil {
		t.Fatal("quota lost on restart")
	}
	if a.UsageAt(time.Now().UTC().AddDate(0, 0, 32)) != 0 {
		t.Fatal("usage did not roll over")
	}
	if err = s.CancelSearchAttempt(a, false); err != nil {
		t.Fatal(err)
	}
	expired := time.Now().Unix() - 1
	if _, err = s.SaveSearchService(id, SearchServicePatch{Expires: &expired}, rev()); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.ReserveSearchAttempt(key.Key, "", nil, false); err == nil {
		t.Fatal("expired service selected")
	}
}

func TestSearchPoolSharedProxyCooldown(t *testing.T) {
	s, _, _ := userFixture(t, KeyBudget{})
	c, _ := s.ProxySnapshot()
	proxy, err := s.PutProxy("", config.EgressProxy{Name: "fixture", Protocol: "http", Host: "127.0.0.1", Port: 17171, Enabled: true}, nil, c.Revision)
	if err != nil {
		t.Fatal(err)
	}
	add := func(name string) string {
		id, err := s.SaveSearchService("", SearchServicePatch{Name: &name, Provider: &name, ProxyID: &proxy}, s.SearchCatalog().Revision)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	a, b := add("brave"), add("exa")
	v, p, err := s.ReserveSearchAttempt("", a, nil, true)
	if err != nil || p == nil || p.ID != proxy {
		t.Fatal("missing bound proxy", err)
	}
	if err = s.FailSearchAttempt(v, true, time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.ReserveSearchAttempt("", b, nil, true); err == nil {
		t.Fatal("shared failing proxy was retried")
	}
	if !s.searchServiceCooldown[a].IsZero() {
		t.Fatal("proxy failure cooled service")
	}
	s.searchProxyCooldown[proxy] = time.Now().Add(-time.Second)
	if _, _, err = s.ReserveSearchAttempt("", b, nil, true); err != nil {
		t.Fatal(err)
	}
	c, _ = s.ProxySnapshot()
	if err = s.DeleteProxy(proxy, c.Revision); err == nil {
		t.Fatal("deleted proxy still bound to search services")
	}
}
