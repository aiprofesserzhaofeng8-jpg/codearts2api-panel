package storage

import (
	"path/filepath"
	"reflect"
	"testing"

	"codearts2api/internal/accounts"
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
