package storage

import (
	"testing"

	"codearts2api/internal/access"
)

func TestHasAccountsReportsPresenceNotEligibility(t *testing.T) {
	s := testPool(t, 1)
	if !s.SetAccountEnabled("0", false) || !s.HasAccounts() {
		t.Fatal("disabled account must count for the empty-pool guard")
	}
	if !s.RemoveAccount("0") || s.HasAccounts() {
		t.Fatal("last account removed, expected empty pool")
	}
}

func TestAdmissionScopeOwnsNestedGrants(t *testing.T) {
	s, u, key := userFixture(t, KeyBudget{})
	m := createUnified(t, s)
	group := s.CanonicalGroups()[0]
	off := false
	group.ModelRules = []access.ModelRule{{ID: "journal-model", Visible: &off}}
	source := m.Sources[0].ID
	group.UnifiedModels = []access.UnifiedGrant{{ModelID: m.ID, Visible: true, Callable: true, SourceMode: "selected", SourceIDs: []string{source}}}
	if _, err := s.SaveUnifiedGroup(group, group.Revision); err != nil {
		t.Fatal(err)
	}
	keyScope, err := s.AccessScope(key.Key)
	if err != nil {
		t.Fatal(err)
	}
	userScope, _, err := s.UserScope(u.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, scope := range []AccessScope{keyScope, userScope} {
		if *scope.ModelRules[0].Visible || scope.UnifiedModels[0].SourceIDs[0] != source || scope.ModelMappings[0].Sources[0] != source {
			t.Fatal("caller received another reader's mutations")
		}
		*scope.ModelRules[0].Visible = true
		scope.UnifiedModels[0].SourceIDs[0] = "other"
		scope.ModelMappings[0].Sources[0] = "other"
	}
	original := s.CanonicalGroups()[0]
	if *original.ModelRules[0].Visible || original.UnifiedModels[0].SourceIDs[0] != source {
		t.Fatal("scope exposed the stored policy")
	}
}
