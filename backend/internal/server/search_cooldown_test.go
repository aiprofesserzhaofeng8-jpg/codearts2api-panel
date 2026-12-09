package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"codearts2api/internal/storage"
)

func TestSearchCooldownAcrossRequests(t *testing.T) {
	s, key, _, _ := messagesSearchFixture(t, true)
	first := s.Store.SearchCatalog().Services[0].ID
	name, on, secret := "brave", true, "CREDENTIAL_MARKER"
	second, err := s.Store.SaveSearchService("", storage.SearchServicePatch{Provider: &name, Name: &name, APIKey: &secret}, s.Store.SearchCatalog().Revision)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Store.SaveSearchService(second, storage.SearchServicePatch{Enabled: &on}, s.Store.SearchCatalog().Revision); err != nil {
		t.Fatal(err)
	}
	for _, g := range s.Store.CanonicalGroups() {
		if len(g.SearchServiceIDs) > 0 {
			g.SearchServiceIDs = append(g.SearchServiceIDs, second)
			if _, err = s.Store.SaveUnifiedGroup(g, g.Revision); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err = s.Store.SetDefaultSearchService(storage.AutomaticSearch, s.Store.SearchCatalog().Revision); err != nil {
		t.Fatal(err)
	}

	var trace []string
	statuses := map[string]int{first: 0, second: 200}
	s.Search.HTTP.Transport = probeRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		id := first
		if r.URL.Host == "api.search.brave.com" {
			id = second
		}
		trace = append(trace, id)
		if statuses[id] == 0 {
			return nil, fmt.Errorf("%s: %w", r.Header.Get("X-Subscription-Token"), syscall.ECONNREFUSED)
		}
		return &http.Response{StatusCode: statuses[id], Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"results":[],"web":{"results":[]}}`))}, nil
	})
	var logs eventBuffer
	s.Logger = logs.logger()
	var globalLogs bytes.Buffer
	old := log.Writer()
	log.SetOutput(&globalLogs)
	defer log.SetOutput(old)
	ask := func(id string, want int, wantIDs ...string) {
		t.Helper()
		trace = nil
		w := responseRequest(s, key, "/v1/search", `{"query":"QUERY_MARKER","service_id":"`+id+`"}`)
		if w.Code != want || strings.Join(trace, ",") != strings.Join(wantIDs, ",") {
			t.Fatalf("ask %s: %d %v want %d %v", id, w.Code, trace, want, wantIDs)
		}
	}
	until := func(id string) int64 {
		t.Helper()
		w := adminProbeRequest(t, s, "GET", searchServicesPath, "")
		var payload struct {
			Services []struct {
				ID    string
				Until *int64 `json:"cooldown_until"`
			}
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &payload) != nil {
			t.Fatal(w.Body.String())
		}
		for _, service := range payload.Services {
			if service.ID == id {
				if service.Until == nil {
					return 0
				}
				if *service.Until == 0 {
					t.Fatal("zero field must be omitted")
				}
				return *service.Until
			}
		}
		t.Fatal("missing service")
		return 0
	}
	synctest.Test(t, func(t *testing.T) {
		ask("", 200, first, second)
		end := time.Now().Add(time.Minute).Unix()
		if until(first) != end {
			t.Fatal("expected minute cooldown")
		}
		ask("", 200, second)
		time.Sleep(time.Minute)
		if until(first) != 0 {
			t.Fatal("expired cooldown visible")
		}
		ask("", 200, first, second)
		statuses[second] = 0
		ask(second, 502, second)
		ask("", 502, first, second) // Every eligible service is cooling, including the only untried one.
		statuses[first] = 401
		ask(first, 502, first)
		end = time.Now().Add(5 * time.Minute).Unix()
		if until(first) != end {
			t.Fatal("auth duration")
		}
		probe := func(want int) {
			t.Helper()
			w := adminProbeRequest(t, s, "POST", searchServicesPath+"/"+first+"/test", "{}")
			if w.Code != want {
				t.Fatalf("probe: %d", w.Code)
			}
		}
		statuses[first] = 503
		probe(502)
		if until(first) != end {
			t.Fatal("failed probe changed cooldown")
		}
		statuses[first] = 200
		probe(200)
		if until(first) != 0 {
			t.Fatal("successful probe did not clear cooldown")
		}
		statuses[second] = 200
		ask(second, 200, second)
		if until(second) != 0 {
			t.Fatal("successful search did not clear cooldown")
		}
	})
	for _, marker := range []string{"QUERY_MARKER", "CREDENTIAL_MARKER", "api.search.brave.com", "https://"} {
		if strings.Contains(logs.String(), marker) {
			t.Fatalf("injected logger contains forbidden marker %q", marker)
		}
		if strings.Contains(globalLogs.String(), marker) {
			t.Fatalf("global log contains forbidden marker %q", marker)
		}
	}
	if strings.Contains(globalLogs.String(), "external_search_failed") {
		t.Fatal("external_search_failed written to global log")
	}

	rows := logs.rows(t)
	requireFailure := func(serviceID string, automatic, adminTest bool, want map[string]any) {
		t.Helper()
		for _, row := range rows {
			if row["event"] != "external_search_failed" || row["service_id"] != serviceID ||
				row["automatic"] != automatic || row["admin_test"] != adminTest {
				continue
			}
			if id, ok := row["request_id"].(string); !ok || strings.TrimSpace(id) == "" {
				t.Fatal("search failure missing request_id")
			}
			if _, duplicate := row["error_class"]; duplicate {
				t.Fatal("search failure should use only class")
			}
			checkEvent(t, row, want)
			return
		}
		t.Fatalf("missing search failure for service_id=%q automatic=%t admin_test=%t", serviceID, automatic, adminTest)
	}
	requireFailure(second, true, false, map[string]any{
		"provider": "brave", "upstream_status": 0.0, "client_status": 502.0, "class": "refused",
	})
	requireFailure(first, false, false, map[string]any{
		"provider": "deepseek", "upstream_status": 401.0, "client_status": 502.0, "class": "http_status", "code": "search_upstream_auth",
	})
	requireFailure(first, false, true, map[string]any{
		"provider": "deepseek", "upstream_status": 503.0, "client_status": 502.0, "class": "http_status",
	})
}
