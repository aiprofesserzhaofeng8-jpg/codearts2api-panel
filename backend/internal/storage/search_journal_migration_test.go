package storage

import (
	"codearts2api/internal/config"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSearchMigrationRestarts(t *testing.T) {
	for _, stage := range []string{"before_intent", "intent", "header", "snapshot", "finished", "unknown_header", "wrong_instance", "partial_header"} {
		t.Run(stage, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.json")
			st := State{Version: 17, Settings: DefaultSettings(), ExternalSearch: SearchCatalog{Services: []SearchService{{ID: "service", Name: "fixture", Provider: "exa", Quota: 100, Month: "2026-11", Used: 90}}}}
			st.ModelRoutingRevision = 1
			st.UnifiedModels = []config.UnifiedModel{}
			h := searchHeaderLine(t, 0)
			if stage != "before_intent" && stage != "unknown_header" && stage != "finished" {
				putSearchFile(t, path+searchMigrationSuffix, h)
			}
			if stage != "before_intent" && stage != "intent" {
				putSearchFile(t, searchJournalPath(path), h)
			}
			if stage == "wrong_instance" {
				putSearchFile(t, path+searchMigrationSuffix, `{"format":1,"instance":"other","base_sequence":0}`+"\n")
			}
			if stage == "partial_header" {
				putSearchFile(t, searchJournalPath(path), "{")
			}
			if stage == "snapshot" || stage == "finished" {
				st.Version = 18
				st.SearchInstance = "fixture-a"
				st.SearchJournalEnabled = true
				st.SearchSequence = new(uint64)
			}
			raw, err := json.Marshal(st)
			if err != nil {
				t.Fatal(err)
			}
			putSearchFile(t, path, string(raw))
			s, err := Open(path)
			if stage == "unknown_header" || stage == "wrong_instance" || stage == "partial_header" {
				if err == nil || readSearchFile(t, path) != string(raw) {
					t.Fatal("ambiguous migration accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			again, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			v := again.st.ExternalSearch.Services[0]
			if again.st.Version != 18 || v.Month != "2026-11" || v.Used != 90 || *again.st.SearchSequence != 0 || s.st.SearchInstance != again.st.SearchInstance || stage != "before_intent" && s.st.SearchInstance != "fixture-a" {
				t.Fatal("migration lost counters or identity")
			}
			if _, err = os.Lstat(path + searchMigrationSuffix); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("migration not finalized")
			}
		})
	}
}
func TestSetupRejectsSearchArtifacts(t *testing.T) {
	for _, suffix := range []string{".search.jsonl", searchMigrationSuffix} {
		path := filepath.Join(t.TempDir(), "state.json")
		putSearchFile(t, path+suffix, "")
		if CheckInstallationPath(path) == nil {
			t.Fatal("setup accepted orphan", suffix)
		}
		if _, err := Open(path); err == nil {
			t.Fatal("Open accepted orphan", suffix)
		}
	}
}
