package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/catalog"
	"codearts2api/internal/storage"
)

func TestAdminCreditRestart(t *testing.T) {
	s := newAdminTestServer(t, "slow", "fast", "expired", "missing", "invalidated", "window")
	at := time.Now().UTC().Add(-5 * time.Second)
	seed := func(id string, info *accounts.CreditInfo, when time.Time) {
		t.Helper()
		a := s.Store.Account(id)
		if !s.Store.PublishCredit(a, s.Store.BeginCreditRead(a), info, when) {
			t.Fatal(id)
		}
	}
	old := &accounts.CreditInfo{Available: true, Total: 100, Remaining: 42}
	seed("slow", old, at)
	seed("fast", &accounts.CreditInfo{Available: true, Total: 100}, at.Add(-time.Hour))
	seed("expired", old, at.Add(-25*time.Hour))
	seed("invalidated", old, at)
	zero := 0.0
	seed("window", &accounts.CreditInfo{Available: true, Kind: "windows", Windows: []accounts.QuotaWindow{
		{ID: "five_hour", Name: "untrusted name", Utilization: &zero},
	}}, at)
	if err := s.Store.Save(); err != nil {
		t.Fatal(err)
	}
	reopened, err := storage.Open(s.Store.Path())
	if err != nil {
		t.Fatal(err)
	}
	s.Store = reopened
	s.Credits = accounts.NewCredits(reopened)
	var calls atomic.Int32
	blocked, release := make(chan struct{}), make(chan struct{}, 1)
	defer close(release)
	s.Up.HTTP = &http.Client{Transport: probeRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			close(blocked)
			select {
			case <-release:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
			return probeFakeResponse(r, 503, "unavailable"), nil
		}
		return probeFakeResponse(r, 200, creditBody), nil
	})}
	type row struct {
		ID                 string
		OK, Stale, Missing bool
		Observed           *time.Time `json:"observed_at"`
		Credit             *storage.CreditMetrics
	}
	decode := func(w *httptest.ResponseRecorder) map[string]row {
		t.Helper()
		var body struct{ Accounts []row }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil || len(body.Accounts) == 0 {
			t.Fatal(w.Code, w.Body.String())
		}
		rows := map[string]row{}
		for _, r := range body.Accounts {
			rows[r.ID] = r
		}
		return rows
	}
	get := func(query string) map[string]row {
		t.Helper()
		return decode(adminProbeRequest(t, s, "GET", "/admin/api/credits?"+query, ""))
	}
	check := func(r row, remaining float64, stale bool) {
		t.Helper()
		if !r.OK || r.Missing || r.Stale != stale || (stale && r.Observed == nil) || r.Credit == nil || r.Credit.Remaining == nil || *r.Credit.Remaining != remaining {
			t.Fatalf("unexpected balance: %+v", r)
		}
	}
	missing := func(r row) {
		t.Helper()
		if r.OK || !r.Missing || r.Stale || r.Credit != nil || r.Observed != nil {
			t.Fatalf("expected missing: %+v", r)
		}
	}
	const snapshot = "snapshot=1"
	rows := get(snapshot)
	check(rows["slow"], 42, true)
	check(rows["fast"], 0, true)
	check(rows["invalidated"], 42, true)
	missing(rows["expired"])
	missing(rows["missing"])
	win := rows["window"].Credit
	if win == nil || len(win.Windows) != 1 || win.Windows[0].Name != "5 小时窗口" || win.Windows[0].Utilization == nil || *win.Windows[0].Utilization != 0 || win.Remaining != nil {
		t.Fatalf("window projection: %+v", win)
	}
	if !rows["slow"].Observed.Equal(at) || calls.Load() != 0 {
		t.Fatal("snapshot renewed or queried")
	}
	detail := catalog.UnifiedDetail{SourceStatus: []catalog.SourceStatus{{ID: "codearts/test"}}}
	s.addSourceQuota(&detail)
	if len(detail.SourceStatus[0].Quota) != 0 {
		t.Fatal("restored quota entered model summary")
	}
	s.Credits.Invalidate("invalidated")
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- adminProbeRequest(t, s, "GET", "/admin/api/credits?id=slow", "") }()
	select {
	case <-blocked:
	case <-time.After(3 * time.Second):
		t.Fatal("ordinary query did not reach upstream")
	}
	check(get("id=fast")["fast"], 750, false)
	rows = get(snapshot)
	check(rows["slow"], 42, true)
	check(rows["fast"], 750, false)
	missing(rows["invalidated"])
	release <- struct{}{}
	if decode(<-done)["slow"].OK || get("id=slow")["slow"].OK {
		t.Fatal("failed observation replaced by restored balance")
	}
	missing(get(snapshot)["slow"])
	if calls.Load() != 2 {
		t.Fatalf("unexpected upstream calls: %d", calls.Load())
	}
	check(get("id=slow&fresh=1")["slow"], 750, false)
	check(get(snapshot)["slow"], 750, false)
	if calls.Load() != 3 {
		t.Fatal(calls.Load())
	}
}
