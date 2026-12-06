package storage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestTimeoutSnapshotDefaultsAndExplicitZero(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defaults := s.Settings()
	if defaults.RequestTimeout != 1800 || defaults.RequestTimeoutUnlimited || defaults.StreamIdleTimeout != 300 || defaults.StreamKeepalive != 15 {
		t.Fatal("incorrect new installation defaults")
	}
	if err = s.Save(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot map[string]json.RawMessage
	if err = json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatal(err)
	}
	snapshot["settings"] = json.RawMessage(`{"request_timeout_sec":300}`)
	raw, err = json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got := s.Settings()
	if got.RequestTimeout != 300 || got.StreamIdleTimeout != 300 || got.StreamKeepalive != 15 || got.RequestTimeoutUnlimited {
		t.Fatal("incorrect upgrade defaults")
	}
	if err = s.UpdateSettingsAndSave(func(c *Settings) { c.RequestTimeoutUnlimited = true; c.StreamKeepalive = 0 }); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got = s.Settings()
	if got.StreamKeepalive != 0 || got.TotalTimeout() != 0 || got.RequestTimeout != 300 {
		t.Fatal("explicit settings lost")
	}
}
