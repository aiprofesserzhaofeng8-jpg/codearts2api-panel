package storage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"codearts2api/internal/access"
	"codearts2api/internal/accounts"
	"codearts2api/internal/catalog"
	"codearts2api/internal/config"
	"codearts2api/internal/registry"
)

func TestCustomChannelExplicitAdmission(t *testing.T) {
	s := testPool(t, 0)
	customFixture(t, s, "c_a")
	customFixture(t, s, "c_b")
	const first = "custom/c_a/org/foo"
	const second = "custom/c_b/org/foo"
	d := registry.New()
	mg := catalog.NewManagement(s, d, nil)
	m, err := mg.Save(config.UnifiedModel{Name: "research-chat", Enabled: true, Sources: []config.ModelSource{{ID: first, Enabled: true}, {ID: second, Enabled: true}}}, nil, 0, s.UnifiedSnapshot().Revision)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		ids     []string
		mode    string
		sources []string
		allow   bool
	}{
		{"unrestricted", nil, "", nil, false},
		{"all", []string{"c_a", "c_b"}, "all", []string{}, false},
		{"different account", []string{"c_b"}, "selected", []string{first}, false},
		{"fixed", []string{"c_a", "c_b"}, "selected", []string{first}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := ""
			if tc.mode != "" {
				group, err := s.SaveUnifiedGroup(AccountGroup{Name: tc.name, AccountIDs: tc.ids, UnifiedModels: []access.UnifiedGrant{{ModelID: m.ID, Visible: true, Callable: true, SourceMode: tc.mode, SourceIDs: tc.sources}}}, 0)
				if err != nil {
					t.Fatal(err)
				}
				k, err := s.AddKeyInGroupAndSave(tc.name, group.ID)
				if err != nil {
					t.Fatal(err)
				}
				key = k.Key
			}
			restored, err := Open(s.Path())
			if err != nil {
				t.Fatal(err)
			}
			routing := catalog.NewRouting(restored, d)
			settings := restored.Settings()
			settings.ModelAliases = map[string]string{"shortcut": first}
			for _, name := range []string{first, second, "shortcut", "org/foo"} {
				if _, _, err := routing.Resolve(key, settings, name); err == nil {
					t.Fatal("resolved raw or alias", name)
				}
			}
			if a, release, _ := restored.AcquireAccountForKey("", first, nil, key); a != nil {
				release()
				t.Fatal("raw lease")
			}
			list, err := routing.VisibleModels(key)
			if err != nil {
				t.Fatal(err)
			}
			visible := false
			for _, row := range list {
				if row.ID == m.Name {
					visible = true
				}
				if row.ID == first || row.ID == second {
					t.Fatal("raw listed")
				}
			}
			if visible != tc.allow {
				t.Fatal("visible", visible)
			}
			_, plan, err := routing.Resolve(key, settings, m.Name)
			if (err == nil) != tc.allow {
				t.Fatal("authorization", err)
			}
			selection := unifiedSelection(restored, m)
			take := func() (*accounts.Account, string, func(), error) {
				return restored.AcquireUnifiedAccount("", m.Name, []string{first, second}, nil, key, selection)
			}
			a, id, release, err := take()
			defer release()
			if !tc.allow {
				if a != nil || err == nil {
					t.Fatal("unauthorized lease", id, err)
				}
				return
			}
			if err != nil || a == nil || id != first || len(plan.IDs) != 1 || plan.IDs[0] != first {
				t.Fatal(id, plan, err)
			}
			if a, id, release, _ := take(); a != nil {
				release()
				t.Fatal("spilled into other channel while busy", id)
			}
			release()
			if _, err := restored.RemoveAccountAndSave("c_a"); err != nil {
				t.Fatal(err)
			}
			customFixture(t, restored, "c_c")
			if a, id, release, _ := take(); a != nil {
				release()
				t.Fatal("stale lease", id)
			}
		})
	}
}

func TestDefaultModelGrantExcludesCustomSource(t *testing.T) {
	s := testPool(t, 0)
	customFixture(t, s, "c_a")
	// Existing definitions can retain a manually added channel when a preset
	// updates the same public model. Applying that preset must not grant it.
	model, err := catalog.NewManagement(s, registry.New(), nil).Save(config.UnifiedModel{Name: "research-chat", Enabled: true, Sources: []config.ModelSource{{ID: "custom/c_a/org/foo", Enabled: true}}}, nil, 0, s.UnifiedSnapshot().Revision)
	if err != nil {
		t.Fatal(err)
	}
	group, err := s.SaveUnifiedGroup(AccountGroup{Name: "preset", AccountIDs: []string{"c_a"}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ApplyDefaultModels([]config.UnifiedModel{model}, s.UnifiedSnapshot().Revision, group.ID, group.Revision, nil); err != nil {
		t.Fatal(err)
	}
	for _, g := range s.Groups() {
		if g.ID == group.ID && len(g.UnifiedModels) > 0 {
			t.Fatal("preset granted a channel", g.UnifiedModels)
		}
	}
}

func TestCustomCredentialCASAndPreview(t *testing.T) {
	s := testPool(t, 0)
	a := customFixture(t, s, "c_a")
	target, old := s.ModelSyncTarget(a.ID)
	next := json.RawMessage(`{"channel_id":"c_a","api_key":"new","base_url":"https://api.example.com/v1"}`)
	path := s.path
	blocker := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(blocker, nil, 0600); err != nil {
		t.Fatal(err)
	}
	s.path = filepath.Join(blocker, "state.json")
	if err := s.CommitAccountConfiguration(a.ID, a.Credentials, next); err == nil || string(s.Account(a.ID).Credentials) != string(a.Credentials) {
		t.Fatal("failed change published")
	}
	s.path = path
	if err := s.CommitAccountConfiguration(a.ID, a.Credentials, next); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveModelSnapshot(target, old); !errors.Is(err, accounts.ErrCredentialChanged) {
		t.Fatal("old key preview", err)
	}
	if err := s.CommitAccountConfiguration(a.ID, a.Credentials, a.Credentials); !errors.Is(err, accounts.ErrCredentialChanged) {
		t.Fatal("stale key", err)
	}
	target, old = s.ModelSyncTarget(a.ID)
	if err := s.SaveModelSnapshot(target, old); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveModelSnapshot(target, old); !errors.Is(err, accounts.ErrCredentialChanged) {
		t.Fatal("old snapshot", err)
	}
}
