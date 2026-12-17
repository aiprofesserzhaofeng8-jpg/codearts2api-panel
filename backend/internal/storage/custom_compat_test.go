package storage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"codearts2api/internal/accounts"
)

func customFixture(t *testing.T, s *Store, id string) *accounts.Account {
	t.Helper()
	a := &accounts.Account{ID: id, Provider: "custom", Scope: id, ExternalID: id, Name: "测试服务", Enabled: true, Source: "manual", Status: "ok", MaxInFlight: 1}
	raw, err := json.Marshal(map[string]string{"base_url": "https://api.example.com/v1", "api_key": "fixture", "channel_id": id})
	if err != nil {
		t.Fatal(err)
	}
	a.Credentials = raw
	if _, err := s.UpsertAccountAndSave(a, false); err != nil {
		t.Fatal(err)
	}
	target, _ := s.ModelSyncTarget(id)
	m := accounts.ModelObservation{ID: "org/foo", Name: "org/foo"}
	if err := s.SaveModelSnapshot(target, &accounts.ModelSnapshot{
		List:     accounts.ModelList{Provider: a.Provider, Scope: id, AccountID: id, ObservedAt: time.Now().UTC(), Models: []accounts.ModelObservation{m}},
		Excluded: []string{"hidden"}, Published: map[string]accounts.ModelObservation{m.ID: m},
	}); err != nil {
		t.Fatal(err)
	}
	return a
}

// Keep this fixture runnable on the pre-channel schema 18 reader. All fields
// used here already exist in that release, including exclusions and ownership.
func TestCustomChannelSchema18Compatibility(t *testing.T) {
	s := testPool(t, 0)
	a := customFixture(t, s, "c_a")
	customFixture(t, s, "c_b")
	_, want := s.ModelSyncTarget(a.ID)
	// Back up the stopped instance, including journals, then reopen and resave.
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Dir(s.Path()))); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		restored, err := Open(filepath.Join(dir, filepath.Base(s.Path())))
		if err != nil {
			t.Fatal(err)
		}
		got := restored.Account(a.ID)
		if got == nil || got.Scope != a.Scope || got.ExternalID != a.ExternalID || got.Provider != a.Provider || restored.st.Version != 18 {
			t.Fatal("lost channel identity or changed schema")
		}
		var credentials map[string]string
		if err := json.Unmarshal(got.Credentials, &credentials); err != nil || credentials["api_key"] != "fixture" || credentials["channel_id"] != a.Scope || credentials["base_url"] != "https://api.example.com/v1" {
			t.Fatal("lost opaque credential")
		}
		_, snap := restored.ModelSyncTarget(a.ID)
		if !reflect.DeepEqual(snap, want) {
			t.Fatal("changed model or exclusion list")
		}
		for _, id := range []string{"c_a", "c_b"} {
			owners := restored.PublishedModels()["custom/"+id+"/org/foo"].SyncedOwners
			if len(owners) != 1 || !owners[id] {
				t.Fatal("lost model isolation")
			}
		}
		if err := restored.Save(); err != nil {
			t.Fatal(err)
		}
	}
}
