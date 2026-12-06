package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"codearts2api/internal/codearts"
	"codearts2api/internal/config"
	"codearts2api/internal/provider"
	"codearts2api/internal/storage"
	"codearts2api/internal/usage"
	"codearts2api/internal/workbuddy"
)

func TestWorkBuddyExplicitDeadlineFailover(t *testing.T) {
	for _, status := range []int{429, 503} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			deadline := time.Now().UTC().Truncate(time.Second).Add(80 * time.Second)
			var sequence []string
			s, key, _ := nativeWBServer(t, func(w http.ResponseWriter, r *http.Request) {
				var body struct{ Model string }
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != "shared" {
					t.Errorf("unexpected model %q err=%v", body.Model, err)
				}
				if r.Header.Get("Authorization") == "Bearer wb-access-cn" {
					sequence = append(sequence, "A")
					w.Header().Set("Retry-After", deadline.Format(http.TimeFormat))
					w.WriteHeader(status)
					return
				}
				sequence = append(sequence, "B")
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, summaryFixture("BACKUP_OK", "stop", 10, 4))
			})
			addWB(t, s, "cn", time.Now().Add(time.Hour).Unix())
			addWBBackup(t, s)
			s.Store.UpdateSettings(func(st *storage.Settings) { st.MaxRetries = 2 })
			gw := httptest.NewServer(s.Handler())
			defer gw.Close()
			path := "/v1/chat/completions"
			req, _ := http.NewRequest("POST", gw.URL+path, strings.NewReader(recoveryBody(path, false)))
			req.Header.Set("Authorization", "Bearer "+key)
			resp, err := gw.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			health := s.Store.ModelHealthSnapshot()
			model := "workbuddy/cn/shared"
			if strings.Join(sequence, ",") != "A,B" || resp.StatusCode != 200 || strings.Count(string(body), "BACKUP_OK") != 1 {
				t.Errorf("calls=%v status=%d body=%s", sequence, resp.StatusCode, body)
			}
			if got := health["wb-cn"][model].CooldownUntil; got != deadline.Unix() {
				t.Errorf("A deadline=%d want=%d", got, deadline.Unix())
			}
			if got := health["backup"][model].CooldownUntil; got != 0 {
				t.Errorf("B deadline=%d", got)
			}
			logs := s.Store.Logs(2)
			if len(logs) != 1 || logs[0].Attempts != 2 || logs[0].Status != 200 {
				t.Errorf("unexpected settlement %+v", logs)
			}
		})
	}
}

func addWBBackup(t *testing.T, s *Server) {
	t.Helper()
	expires := time.Now().Add(time.Hour).Unix()

	raw, _ := json.Marshal(workbuddy.Credentials{AccessToken: "backup-access", UID: "backup", Realm: "cn", ExpiresAt: expires})
	if _, err := s.Store.UpsertAccountAndSave(&codearts.Account{ID: "backup", Provider: provider.WorkBuddy, Scope: "cn", ExternalID: "backup", Credentials: raw, Enabled: true}, false); err != nil {
		t.Fatal(err)
	}
	grantFixtureAccounts(t, s.Store)
}

func TestWorkBuddyFinalDeadline(t *testing.T) {
	for _, tc := range []struct {
		name          string
		status, limit int
		backup        bool
		wait          int
	}{
		{"two rate limits", 429, 2, true, 20}, {"one attempt allowed", 429, 1, true, 20}, {"one second unavailable", 503, 2, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []int
			start := time.Now().UTC().Truncate(time.Second)
			s, key, _ := nativeWBServer(t, func(w http.ResponseWriter, r *http.Request) {
				wait := tc.wait
				if r.Header.Get("Authorization") == "Bearer backup-access" {
					wait = 60
				}
				calls = append(calls, wait)
				w.Header().Set("Retry-After", start.Add(time.Duration(wait)*time.Second).Format(http.TimeFormat))
				if tc.wait == 1 {
					w.Header().Set("Retry-After", "1")
				}
				w.WriteHeader(tc.status)
			})
			addWB(t, s, "cn", time.Now().Add(time.Hour).Unix())
			if tc.backup {
				addWBBackup(t, s)
			}
			s.Store.UpdateSettings(func(st *storage.Settings) { st.MaxRetries = tc.limit })
			path := "/v1/chat/completions"
			w := responseRequest(s, key, path, recoveryBody(path, false))
			slack := 0
			if tc.wait == 1 {
				slack = 1
			}
			remaining, err := strconv.Atoi(w.Header().Get("Retry-After"))
			if err != nil || remaining > tc.wait+slack || int64(remaining) < start.Unix()+int64(tc.wait)-time.Now().Unix() || w.Code != tc.status {
				t.Fatalf("calls=%v status=%d retry-after=%q", calls, w.Code, w.Header().Get("Retry-After"))
			}
			want := []int{tc.wait}
			if tc.backup && tc.limit > 1 {
				want = append(want, 60)
			}
			if fmt.Sprint(calls) != fmt.Sprint(want) {
				t.Fatalf("calls=%v want=%v", calls, want)
			}
			if got := s.Store.ModelHealthSnapshot()["wb-cn"]["workbuddy/cn/shared"].CooldownUntil; got < start.Unix()+int64(tc.wait) || got > time.Now().Unix()+int64(tc.wait+slack) {
				t.Fatal(got)
			}
		})
	}
}

func TestWorkBuddyBusinessDeadline(t *testing.T) {
	for _, httpStatus := range []int{200, 400} {
		for code, mapped := range map[int]int{6004: 429, 6021: 503} {
			t.Run(fmt.Sprintf("%d/%d", httpStatus, code), func(t *testing.T) {
				deadline := time.Now().Add(time.Minute).UTC().Truncate(time.Second)
				calls := 0
				s, key, _ := nativeWBServer(t, func(w http.ResponseWriter, r *http.Request) {
					calls++
					w.Header().Set("Retry-After", deadline.Format(http.TimeFormat))
					w.WriteHeader(httpStatus)
					body := fmt.Sprintf(`{"code":%d}`, code)
					if httpStatus == 200 {
						fmt.Fprintf(w, "data: %s\n\n", body)
					} else {
						io.WriteString(w, body)
					}
				})
				addWB(t, s, "cn", time.Now().Add(time.Hour).Unix())
				path := "/v1/chat/completions"
				w := responseRequest(s, key, path, recoveryBody(path, false))
				h := s.Store.ModelHealthSnapshot()["wb-cn"]["workbuddy/cn/shared"]
				if calls != 1 || w.Code != mapped || h.CooldownUntil != deadline.Unix() || h.RateLimited != (mapped == 429) {
					t.Fatalf("calls=%d status=%d health=%+v", calls, w.Code, h)
				}
			})
		}
	}
}

func TestWorkBuddyRateLimitAfterDelivery(t *testing.T) {
	for path, end := range map[string]string{"/v1/chat/completions": "rate_limit_error", "/v1/messages": "event: error", "/v1/responses": "response.failed"} {
		for _, frame := range []string{`{"content":"PARTIAL_EXACT"}`, `{"tool_calls":[{"index":0,"id":"call_fixture","type":"function","function":{"name":"PARTIAL_EXACT","arguments":"{}"}}]}`} {
			t.Run(path, func(t *testing.T) {
				deadline := time.Now().Add(time.Minute).UTC().Truncate(time.Second)
				calls := 0
				s, key, _ := nativeWBServer(t, func(w http.ResponseWriter, r *http.Request) {
					calls++
					w.Header().Set("Retry-After", deadline.Format(http.TimeFormat))
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":%s}]}\n\ndata: {\"code\":6004}\n\n", frame)
				})
				addWB(t, s, "cn", time.Now().Add(time.Hour).Unix())
				addWBBackup(t, s)
				s.Store.UpdateSettings(func(st *storage.Settings) { st.MaxRetries = 2 })
				w := responseRequest(s, key, path, recoveryBody(path, true))
				log := s.Store.Logs(1)[0]
				report := usage.PassiveHealth(s.Store.UsageSnapshot(), usage.HealthQuery{To: time.Now().Unix()})
				if report.Final.Known != 1 || report.Final.Succeeded != 0 || report.FirstToken.Count != 0 {
					t.Fatalf("partial reply in final health: %+v", report)
				}
				if calls != 1 || w.Code != 200 || !strings.Contains(w.Body.String(), "PARTIAL_EXACT") || !strings.Contains(w.Body.String(), end) || log.Status != 429 || log.Attempts != 1 || s.Store.ModelHealthSnapshot()["wb-cn"]["workbuddy/cn/shared"].CooldownUntil != deadline.Unix() {
					t.Fatalf("calls=%d http=%d log status=%d body=%s", calls, w.Code, log.Status, w.Body.String())
				}
			})
		}
	}
}

func TestUnifiedWorkBuddyCoolingSources(t *testing.T) {
	for _, state := range []string{"limited", "disabled", "full", "stream"} {
		t.Run(state, func(t *testing.T) {
			hits := 0
			s, key, _ := nativeWBServer(t, func(http.ResponseWriter, *http.Request) { hits++ })
			expires := time.Now().Add(time.Hour).Unix()
			addWB(t, s, "cn", expires)
			addWB(t, s, "global", expires)
			cn, global := "workbuddy/cn/shared", "workbuddy/global/shared"
			_, err := s.Store.SaveUnifiedModel(config.UnifiedModel{Name: "wb-shared", Enabled: true, Sources: []config.ModelSource{{ID: cn, Enabled: true}, {ID: global, Enabled: true}}}, nil, 0, s.Store.UnifiedSnapshot().Revision, nil)
			if err != nil {
				t.Fatal(err)
			}
			grantFixtureAccounts(t, s.Store)
			if state == "full" {
				if ok, err := s.Store.SetAccountConcurrencyAndSave("wb-global", 1); !ok || err != nil {
					t.Fatal(ok, err)
				}
				acct, release, err := s.Store.AcquireAccountForKey("", global, nil, key)
				if err != nil || acct == nil {
					t.Fatal("fixture failed to occupy global source", err)
				}
				defer release()
			}
			start := time.Now().Unix()
			s.Store.MarkModelFailure("wb-cn", cn, "fixture", 3, start+20, true)
			if state == "stream" {
				s.Store.MarkModelStreamCooldown("wb-global", global, "fixture", 60)
			} else {
				s.Store.MarkModelFailure("wb-global", global, "fixture", 3, start+60, true)
			}
			if state == "disabled" {
				s.Store.SetAccountEnabled("wb-global", false)
			}
			path := "/v1/chat/completions"
			w := responseRequest(s, key, path, mappedBody(path, false, "wb-shared"))
			status, reason := 503, "model_sources_unavailable"
			if state == "limited" {
				status, reason = 429, "model_sources_rate_limited"
			}
			if w.Code != status || hits != 0 || !strings.Contains(w.Body.String(), reason) {
				t.Fatalf("upstream calls=%d http=%d body=%s", hits, w.Code, w.Body.String())
			}
			h := w.Header().Get("Retry-After")
			if state == "limited" || state == "stream" {
				remaining, err := strconv.ParseInt(h, 10, 64)
				if err != nil || remaining > 20 || remaining < start+20-time.Now().Unix() {
					t.Fatalf("retry-after=%q", h)
				}
			} else if h != "" {
				t.Fatal("unexpected wait for mixed causes", h)
			}
		})
	}
}
