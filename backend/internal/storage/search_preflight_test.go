package storage

import (
	"maps"
	"os"
	"path/filepath"
	"testing"
)

func TestSearchMigrationPreflightReadOnly(t *testing.T) {
	for _, tc := range []struct {
		name, suffix string
		ready        bool
	}{
		{"missing", "", false},
		{"wrong_instance", "", false},
		{"corrupt_record", "{}\n", false},
		{"repairable_tail", "{", true},
		{"healthy", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.json")
			s, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Save(); err != nil {
				t.Fatal(err)
			}
			journal := searchJournalPath(path)
			if tc.name == "missing" {
				if err := os.Remove(journal); err != nil {
					t.Fatal(err)
				}
			} else {
				instance := s.st.SearchInstance
				if tc.name == "wrong_instance" {
					instance = "fixture-other"
				}
				line, err := encodeSearchLine(searchJournalHeader{searchJournalFormat, instance, 0})
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(journal, append(line, tc.suffix...), 0600); err != nil {
					t.Fatal(err)
				}
			}
			before, err := directoryHashes(filepath.Dir(path))
			if err != nil {
				t.Fatal(err)
			}
			r, err := CheckStateMigration(path)
			if err != nil || r.Ready != tc.ready {
				t.Fatalf("ready=%t, err=%v", r.Ready, err)
			}
			after, err := directoryHashes(filepath.Dir(path))
			if err != nil || !maps.Equal(before, after) {
				t.Fatal("preflight modified source")
			}
		})
	}
}
