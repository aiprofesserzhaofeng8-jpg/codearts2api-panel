package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"codearts2api/internal/storage"
)

func TestRecentMetricsScrape(t *testing.T) {
	s := newAdminTestServer(t)
	handler := s.Handler()
	scrape := func(auth bool, want int) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
		if auth {
			req.AddCookie(fixtureAdminCookie(s))
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("scrape: HTTP %d, headers %v", w.Code, w.Header())
		}
		return w.Body.String()
	}
	if body := scrape(true, 200); !strings.Contains(body, "codearts2api_recent_records 0\n") || strings.Contains(body, "{provider=") {
		t.Fatal("empty window must not fabricate provider samples")
	}
	ms := func(n int64) *int64 { return &n }
	entries := []storage.LogEntry{
		{Provider: "kiro", RequestKind: "inference", Status: 200, Stream: true, FirstTokenMS: ms(0)},
		{Provider: "kiro", RequestKind: "summary", Status: 200, Stream: true, FirstTokenMS: ms(1250),
			Attempts: 3, AttemptDetails: []storage.RequestAttempt{
				{Number: 1, Account: "private-A"}, {Number: 2, Account: "private-A"}, {Number: 3, Account: "private-B"},
			}},
		{Provider: "kiro", RequestKind: "inference", Status: 502, Stream: true, FirstTokenMS: ms(9000)},
		{Provider: "kiro", RequestKind: "inference", Status: 200, Err: "private-error"},
		{Provider: "kiro", RequestKind: "inference", Status: 403, ClientRejected: true},
		{Provider: "kiro", RequestKind: "growth", Status: 500},
		{Provider: "brave", RequestKind: "search", SearchServiceID: "private-id", Attempts: 3, Status: 502},
		{Provider: "brave", RequestKind: "search", SearchServiceID: "private-id", Attempts: 2, Status: 200},
		{Provider: "workbuddy", RequestKind: "search", Status: 400},
		{Provider: "private-name\"\n", RequestKind: "inference", Status: 200, Stream: true},
		{RequestKind: "inference", Status: 200, FirstTokenMS: ms(100)},
	}
	for _, e := range entries {
		e.Key, e.RequestID, e.Model = "private-key", "private-request", "private-model"
		if err := s.Store.Record(e, 0); err != nil {
			t.Fatal(err)
		}
	}
	s.Store.ClearLogs()
	if strings.Contains(scrape(false, 401), "codearts2api_") {
		t.Fatal("unauthenticated scrape exposed metrics")
	}
	before := s.Store.Stats()
	body := scrape(true, 200)
	if strings.Contains(body, "private-") || strings.Contains(body, "NaN") || strings.Contains(body, "Inf") {
		t.Fatal("private or non-finite metric")
	}
	for _, sample := range []string{
		"records 11",
		`requests{provider="kiro"} 4`,
		`failed_requests{provider="kiro"} 2`,
		`failure_ratio{provider="kiro"} 0.5`,
		`first_token_samples{provider="kiro"} 2`,
		`first_token_p50_seconds{provider="kiro"} 0`,
		`first_token_p95_seconds{provider="kiro"} 1.25`,
		`account_name_changes{provider="kiro"} 1`,
		`search_requests{provider="brave"} 2`,
		`search_failures{provider="brave"} 1`,
		`search_failures{provider="workbuddy"} 1`,
		`requests{provider="unknown"} 2`,
		`first_token_samples{provider="unknown"} 0`,
	} {
		name, _, _ := strings.Cut(sample, "{")
		name, _, _ = strings.Cut(name, " ")
		if strings.Count(body, "\ncodearts2api_recent_"+sample+"\n") != 1 ||
			strings.Count(body, "# TYPE codearts2api_recent_"+name+" gauge\n") != 1 {
			t.Errorf("missing or duplicate gauge: %s", sample)
		}
	}
	if strings.Contains(body, `failure_ratio{provider="brave"}`) || strings.Contains(body, `first_token_p50_seconds{provider="unknown"}`) {
		t.Fatal("missing denominator or timing was reported as zero")
	}
	if s.Store.Stats() != before || len(s.Store.Logs(1)) != 0 {
		t.Fatal("scrape changed accounting or logs")
	}
}

func TestRecentMetricsSearchSettlement(t *testing.T) {
	s, key, calls, status := messagesSearchFixture(t, true)
	for _, code := range []int{200, 503} {
		*status = code
		w := responseRequest(s, key, "/v1/search", `{"query":"paper"}`)
		if (code == 200 && w.Code != 200) || (code == 503 && w.Code < 500) {
			t.Fatalf("upstream %d, gateway %d", code, w.Code)
		}
	}
	for range 2 {
		req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
		req.AddCookie(fixtureAdminCookie(s))
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		body := w.Body.String()
		if w.Code != 200 || *calls != 2 ||
			!strings.Contains(body, "codearts2api_recent_search_requests{provider=\"deepseek\"} 2\n") ||
			!strings.Contains(body, "codearts2api_recent_search_failures{provider=\"deepseek\"} 1\n") {
			t.Fatalf("unexpected search metrics: HTTP %d calls=%d\n%s", w.Code, *calls, body)
		}
	}
}
