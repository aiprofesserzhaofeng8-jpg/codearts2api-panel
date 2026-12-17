package storage

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"codearts2api/internal/access"
	"codearts2api/internal/accounts"
	"codearts2api/internal/config"
	"codearts2api/internal/provider"
)

func TestChannelSetupRollback(t *testing.T) {
	s := testPool(t, 1)
	g, err := s.SaveUnifiedGroup(AccountGroup{Name: "test", AccountIDs: []string{"0"}, AllowlistEnabled: true}, 0)
	if err != nil {
		t.Fatal(err)
	}
	a := &accounts.Account{ID: "c_test", Scope: "c_test", ExternalID: "c_test", Name: "test", Enabled: true, Provider: provider.Custom}
	m := accounts.ModelObservation{ID: "org/a"}
	snap := &accounts.ModelSnapshot{List: accounts.ModelList{AccountID: a.ID, Scope: a.Scope, Provider: a.Provider, Models: []accounts.ModelObservation{m}}, Published: map[string]accounts.ModelObservation{m.ID: m}}
	b := &accounts.Account{ID: "c_backup", Scope: "c_backup", ExternalID: "c_backup", Name: "backup", Enabled: true, Provider: provider.Custom}
	second := snap.Clone()
	second.List.AccountID, second.List.Scope = b.ID, b.Scope
	members := []ChannelMember{{a, snap}, {b, second}}
	models, groups, prev := s.UnifiedSnapshot(), s.CanonicalGroups(), s.Accounts()
	check := func() {
		t.Helper()
		if !reflect.DeepEqual(models, s.UnifiedSnapshot()) || !reflect.DeepEqual(groups, s.CanonicalGroups()) || !reflect.DeepEqual(prev, s.Accounts()) || len(s.PublishedModels()) != 0 || s.st.accountModelSnapshots[a.ID] != nil || s.st.accountModelSnapshots[b.ID] != nil {
			t.Fatal("partial channel publication")
		}
	}
	save := func(targets ...ChannelGroup) error {
		return s.ConfigureChannel(members, []string{"bot"}, models.Revision, targets, "")
	}
	good := ChannelGroup{g.ID, g.Revision}
	for _, targets := range [][]ChannelGroup{nil, {{g.ID, g.Revision + 1}}, {good, good}, {good, {"removed", 1}}} {
		if err = save(targets...); err == nil {
			t.Fatal("unexpected save", targets)
		}
		check()
	}
	path := s.path
	s.path = filepath.Join(path, "impossible")
	if err = save(good); err == nil {
		t.Fatal("save should fail")
	}
	s.path = path
	check()
	if err = save(good); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	saved := reopened.CanonicalGroups()[0]
	if len(saved.AccountIDs) != 3 || saved.AccountIDs[0] != "0" || saved.Revision != g.Revision+1 || len(saved.ModelIDs) != 2 || len(saved.UnifiedModels) != 1 {
		t.Fatal("batch group not recovered")
	}
	for _, id := range []string{"custom/c_test/org/a", "custom/c_backup/org/a"} {
		if !groupScopeLocked(saved).GrantsSource(saved.UnifiedModels[0], id) || !reopened.IsPublishedModel(id) {
			t.Fatal("batch member not recovered", id)
		}
	}
}

func TestChannelRoutingAdmission(t *testing.T) {
	s := testPool(t, 0)
	customFixture(t, s, "c_a")
	customFixture(t, s, "c_b")
	const first, second = "custom/c_a/org/foo", "custom/c_b/org/foo"
	m, err := s.SaveUnifiedModel(config.UnifiedModel{Name: "pref-chat", Enabled: true, Sources: []config.ModelSource{{ID: first, Enabled: true}, {ID: second, Enabled: true}}}, nil, 0, s.UnifiedSnapshot().Revision, nil)
	if err != nil {
		t.Fatal(err)
	}
	models := []string{first, second}
	grantKey := func(name string, ids []string) string {
		t.Helper()
		g, e := s.SaveUnifiedGroup(AccountGroup{Name: name, AccountIDs: []string{"c_a", "c_b"}, UnifiedModels: []access.UnifiedGrant{{ModelID: m.ID, Visible: true, Callable: true, SourceMode: "selected", SourceIDs: ids}}}, 0)
		if e != nil {
			t.Fatal(e)
		}
		k, e := s.AddKeyInGroupAndSave(name, g.ID)
		if e != nil {
			t.Fatal(e)
		}
		return k.Key
	}
	key, restricted := grantKey("both", models), grantKey("only b", models[1:])
	base, high := config.RoutePreference{Weight: 1}, config.RoutePreference{Priority: 12, Weight: 5}
	path := s.Path()
	s.path = filepath.Join(path, "bad")
	if s.SetChannelRouting("c_a", base, high) == nil || s.Account("c_a").RoutePreference.Effective() != base {
		t.Fatal("missing rollback")
	}
	s.path = path
	if err = s.SetChannelRouting("c_a", base, high); err != nil {
		t.Fatal(err)
	}
	if s.SetChannelRouting("c_a", base, base) == nil {
		t.Fatal("stale save accepted")
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Account("c_a").RoutePreference != high {
		t.Fatal("lost preferences")
	}
	now := time.Unix(1800000000, 0)
	s.pool.now = func() time.Time { return now }
	sel := unifiedSelection(s, m)
	take := func(key, session, want string) func() {
		t.Helper()
		a, _, release, err := s.AcquireUnifiedAccount(session, m.Name, models, nil, key, sel)
		if err != nil || a == nil || a.ID != want {
			t.Fatalf("wanted %s, got account %v, err %v", want, a != nil, err)
		}
		return release
	}
	take(restricted, "", "c_b")()
	release := take(key, "", "c_a")
	take(key, "", "c_b")()
	release()
	s.MarkModelFailure("c_a", first, "limited", 60, 0, true)
	take(key, "sticky", "c_b")()
	now = now.Add(60 * time.Second)
	take(key, "", "c_a")()
	take(key, "sticky", "c_b")()
	s.CooldownAccount("c_a", "maintenance", 30)
	take(key, "", "c_b")()
	now = now.Add(30 * time.Second)
	take(key, "", "c_a")()
	if ok, e := s.RemoveAccountAndSave("c_a"); !ok || e != nil {
		t.Fatal(e)
	}
	take(key, "", "c_b")()
}
