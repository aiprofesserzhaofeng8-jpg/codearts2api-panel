// C1 wire experiment, compiled only via -overlay. Accept just the synthetic
// TeleAgent shape under test; this is not the production projection policy.
package storage

import (
	"encoding/json"
	"time"
)

func (s *State) loadFixtureCredit(a *accountJSON) {
	raw := a.Credit
	if len(raw) == 0 || len(raw) > 8192 {
		return
	}
	var snap struct {
		Format   int       `json:"format"`
		ID       string    `json:"account_id"`
		Provider string    `json:"provider"`
		Scope    string    `json:"scope"`
		At       time.Time `json:"observed_at"`
		Credit   struct {
			Available bool
			Windows   []struct {
				ID        string
				Remaining *float64
			}
		}
	}
	if json.Unmarshal(raw, &snap) != nil || snap.Format != 1 || snap.ID != a.ID ||
		snap.Provider != a.ProviderID() || snap.Scope != a.Scope || !snap.Credit.Available {
		return
	}
	w := snap.Credit.Windows
	if age := time.Since(snap.At); age < 0 || age > 24*time.Hour || len(w) != 1 ||
		w[0].ID != "balance" || w[0].Remaining == nil || *w[0].Remaining < 0 {
		return
	}
	if s.fixtureCredits == nil {
		s.fixtureCredits = make(map[*byte]json.RawMessage)
	}
	s.fixtureCredits[a.Incarnation] = raw
}
