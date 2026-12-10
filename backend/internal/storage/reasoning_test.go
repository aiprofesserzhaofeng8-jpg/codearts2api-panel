package storage

import (
	"codearts2api/internal/config"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestReasoningPolicyMigrationAndPersistence(t *testing.T) {
	s := testPool(t, 1)
	p := DefaultModelPolicies()["trae/cn/deepseek-v4.1-flash"]
	// A schema-12 snapshot must migrate without enabling any control policy.
	s.st.SearchSequence, s.st.SearchInstance, s.st.SearchJournalEnabled = nil, "", false
	s.st.Version = 12
	raw, err := json.Marshal(s.st)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "state.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	report, err := CheckStateMigration(path)
	if err != nil || !report.Ready || report.FromSchema != 12 || report.ToSchema != StateVersion {
		t.Fatal(report, err)
	}
	loaded, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.st.Version != StateVersion {
		t.Fatal(loaded.st.Version)
	}
	for _, p := range loaded.ModelPolicies() {
		if p.ReasoningPolicy.Mode != "" {
			t.Fatal("migration enabled controls")
		}
	}
	p.ReasoningPolicy = config.ReasoningPolicy{Mode: "validated", DefaultEffort: "high"}
	if err = loaded.SetModelPolicyAndSave("trae/cn/glm-5.3", p); err == nil {
		t.Fatal("unverified source enabled")
	}
	if err = loaded.SetModelPolicyAndSave("mobileclaw/cn/glm-5.3", p); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := reopened.ModelPolicy("mobileclaw/cn/glm-5.3")
	if !ok || got.ReasoningPolicy != p.ReasoningPolicy {
		t.Fatal(got)
	}
	p.ReasoningPolicy.DefaultEffort = "medium"
	if err = reopened.SetModelPolicyAndSave("mobileclaw/cn/glm-5.3", p); err == nil {
		t.Fatal("unsupported default accepted")
	}
	got, _ = reopened.ModelPolicy("mobileclaw/cn/glm-5.3")
	if got.ReasoningPolicy.DefaultEffort != "high" {
		t.Fatal("failed write changed state")
	}
}

func TestSchema15MigrationPreservesFullAndAbsentPolicies(t *testing.T) {
	s := testPool(t, 1)
	src := config.ModelSource{ID: "awsquick/global/fast", Enabled: true}
	full := config.DefaultModelPolicies()["trae/cn/deepseek-v4.1-flash"]
	full.ReasoningPolicy = config.ReasoningPolicy{Mode: "validated", DefaultEffort: "low"}
	var models []config.UnifiedModel
	for i, policy := range []*config.ModelPolicy{&full, nil} {
		m, err := s.SaveUnifiedModel(config.UnifiedModel{Name: []string{"complete", "inherited"}[i], Enabled: true, Sources: []config.ModelSource{src}}, policy, 0, s.UnifiedSnapshot().Revision, map[string]config.ModelPolicy{src.ID: full})
		if err != nil {
			t.Fatal(err)
		}
		models = append(models, m)
	}
	if err := os.Remove(searchJournalPath(s.path)); err != nil {
		t.Fatal(err)
	}
	s.st.SearchSequence, s.st.SearchInstance, s.st.SearchJournalEnabled = nil, "", false
	s.st.Version = 15
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	loaded, err := Open(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := loaded.ModelPolicy(config.UnifiedPolicyKey(models[0].ID)); !ok || p != full {
		t.Fatal("full policy changed", p)
	}
	if _, ok := loaded.ModelPolicy(config.UnifiedPolicyKey(models[1].ID)); ok {
		t.Fatal("absent policy became explicit")
	}
	short := config.ModelPolicy{InheritLimits: true, ReasoningPolicy: config.ReasoningPolicy{Mode: "validated", DefaultEffort: "medium"}}
	if _, err := loaded.SaveUnifiedModel(models[1], &short, models[1].Revision, loaded.UnifiedSnapshot().Revision, nil); err != nil {
		t.Fatal(err)
	}
	again, err := Open(loaded.Path())
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := again.ModelPolicy(config.UnifiedPolicyKey(models[1].ID)); !ok || p != short || again.st.Version != StateVersion {
		t.Fatal("short policy lost on restart", p)
	}
}
