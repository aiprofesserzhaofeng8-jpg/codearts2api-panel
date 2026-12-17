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
	models, groups, prev := s.UnifiedSnapshot(), s.CanonicalGroups(), s.Accounts()
	check := func() {
		t.Helper()
		if !reflect.DeepEqual(models, s.UnifiedSnapshot()) || !reflect.DeepEqual(groups, s.CanonicalGroups()) || !reflect.DeepEqual(prev, s.Accounts()) || len(s.PublishedModels()) != 0 || s.st.accountModelSnapshots[a.ID] != nil {
			t.Fatal("partial channel publication")
		}
	}
	save := func(targets ...ChannelGroup) error {
		return s.ConfigureChannel(a, snap, []string{"bot"}, models.Revision, targets, "")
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
	if len(saved.AccountIDs) != 2 || saved.AccountIDs[0] != "0" || saved.Revision != g.Revision+1 || len(saved.ModelIDs) != 1 || len(saved.UnifiedModels) != 1 || !groupScopeLocked(saved).GrantsSource(saved.UnifiedModels[0], "custom/c_test/org/a") || !reopened.IsPublishedModel("custom/c_test/org/a") {
		t.Fatal("channel not recovered")
	}
}
