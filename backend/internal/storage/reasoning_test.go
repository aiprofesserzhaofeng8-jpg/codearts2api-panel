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
