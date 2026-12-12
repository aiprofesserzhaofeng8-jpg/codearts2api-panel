// Loaded only by scripts/check-credit-snapshot-compat.py into both test binaries.
package storage

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/codearts"
)

func TestCreditCompatibility(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	action := os.Getenv("C1_ACTION")
	s, err := Open("state.json")
	if action == "reject" {
		if err == nil {
			t.Fatal("invalid main state was accepted")
		}
		return
	}
	must(err)
	if s.st.Version != StateVersion {
		t.Fatal("unexpected schema after open")
	}
	if action == "seed" {
		s.UpsertAccount(&accounts.Account{ID: "native", Enabled: true,
			NativeCredential: &codearts.Session{AccessKey: "fixture", SecretKey: "synthetic"}})
		s.UpsertAccount(&accounts.Account{ID: "external", Provider: "teleagent", Scope: "cn",
			Enabled: true, ExternalID: "fixture", Credentials: json.RawMessage(`{"generation":1}`)})
		s.st.ExternalSearch.Services = []SearchService{{
			ID: "search", Name: "fixture", Provider: "brave", Month: time.Now().UTC().Format("2006-01"),
			Quota: 100, Used: 37, Enabled: true, APIKey: "synthetic",
		}}
		g, err := s.SaveGroup(AccountGroup{Name: "fixture", AccountIDs: []string{"external"}, SearchServiceIDs: []string{"search"},
			AllowlistEnabled: true, ModelIDs: []string{"journal-model"}})
		must(err)
		k, err := s.AddKeyInGroupAndSave("fixture", g.ID)
		must(err)
		must(s.SetKeyBudgetAndSave(k.Key, KeyBudget{MaxRequests: 2}, false))
		must(s.Record(journalEntry("committed"), 2, k.Key))
		must(s.Save())
		return
	}
	if len(s.st.Keys) != 1 || len(s.st.Groups) != 1 || len(s.st.Accounts) != 2 {
		t.Fatal("fixture identities lost")
	}
	key := s.st.Keys[0].Key
	scope, err := s.AccessScope(key)
	must(err)
	if !scope.Restricted || !scope.AccountIDs["external"] || scope.AccountIDs["native"] ||
		!scope.AllowsModel("journal-model") || scope.AllowsModel("not-granted") {
		t.Fatal("effective group authorization changed")
	}
	session := codearts.StoredSession(s.Account("native"))
	if session == nil || session.AccessKey != "fixture" || session.SecretKey != "synthetic" {
		t.Fatal("native credential changed")
	}
	services := s.st.ExternalSearch.Services
	want := int64(37)
	if action == "settled" {
		want++
	}
	if len(services) != 1 || services[0].Month != time.Now().UTC().Format("2006-01") || services[0].Used != want || services[0].Quota != 100 {
		t.Fatal("search quota changed")
	}
	if s.st.UsageSequence != uint64(len(s.st.UsageRecords)) || len(s.st.UsageRecords) == 0 {
		t.Fatal("journal checkpoint does not match history")
	}
	if s.st.UsageSequence == 2 {
		if _, err := s.BeginKeyBudget(key); err == nil {
			t.Fatal("journal replay reopened exhausted budget")
		}
	}
	switch action {
	case "model":
		target, _ := s.ModelSyncTarget("external")
		must(s.SaveModelSnapshot(target, &accounts.ModelSnapshot{List: accounts.ModelList{
			AccountID: "external", Provider: "teleagent", Scope: "cn", ObservedAt: time.Now().UTC(),
			Models: []accounts.ModelObservation{{ID: "sample", Name: "fixture", Context: 4096}},
		}}))
	case "replace":
		a := s.Account("external")
		a.Credentials = json.RawMessage(`{"generation":2}`)
		added, err := s.UpsertAccountAndSave(a, true)
		must(err)
		if added {
			t.Fatal("expected same-ID replacement")
		}
	case "journal":
		must(s.Record(journalEntry("pending"), 2, key))
	case "both":
		v, _, err := s.ReserveSearchAttempt(key, "search", nil, false)
		must(err)
		must(s.CancelSearchAttempt(v, false))
		_, _, err = s.ReserveSearchAttempt(key, "search", nil, false)
		must(err)
		must(s.Record(journalEntry("pending"), 2, key))
	case "settled":
		if s.st.UsageSequence != 2 {
			t.Fatal("pending settlement lost")
		}
	case "open": // Observe the actual startup checkpoint before any explicit Save.
	case "save":
		must(s.Save())
	default:
		t.Fatal("unknown fixture action")
	}
}
