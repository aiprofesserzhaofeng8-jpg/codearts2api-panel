//go:build wbclock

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

	"codearts2api/internal/storage"
)

// scripts/check-workbuddy-clock.py fixes the time source on both HTTP hops.
func TestWorkBuddyClockHTTP(t *testing.T) {
	const model = "workbuddy/cn/shared"
	const path = "/v1/chat/completions"
	for _, tc := range []struct {
		status     int
		fractional bool
	}{{429, false}, {503, false}, {429, true}} {
		t.Run(fmt.Sprintf("%d/fraction=%v", tc.status, tc.fractional), func(t *testing.T) {
			received := time.Unix(1000, 0)
			deadline := int64(1060)
			if tc.fractional {
				received = received.Add(400 * time.Millisecond)
				deadline++
			}
			setClock := func(now time.Time) { t.Setenv("WB_CLOCK_NANOS", strconv.FormatInt(now.UnixNano(), 10)) }
			setClock(received)
			var calls []string
			s, key, _ := nativeWBServer(t, func(w http.ResponseWriter, r *http.Request) {
				var body struct{ Model string }
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				account := "B"
				if r.Header.Get("Authorization") == "Bearer wb-access-cn" {
					account = "A"
				}
				calls = append(calls, fmt.Sprintf("%s/%s@%d", account, body.Model, fixtureNow().UnixMilli()))
				if account == "A" {
					hint := "60"
					if tc.status == 503 {
						hint = time.Unix(deadline, 0).UTC().Format(http.TimeFormat)
					}
					w.Header().Set("Retry-After", hint)
					w.WriteHeader(tc.status)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, summaryFixture("B_OK", "stop", 1, 1))
			})
			addWB(t, s, "cn", time.Now().Add(time.Hour).Unix())
			addWBBackup(t, s)
			s.Store.UpdateSettings(func(st *storage.Settings) { st.MaxRetries = 2 })
			gw := httptest.NewServer(s.Handler())
			defer gw.Close()
			request := func() {
				req, _ := http.NewRequest("POST", gw.URL+path, strings.NewReader(recoveryBody(path, false)))
				req.Header.Set("Authorization", "Bearer "+key)
				res, err := gw.Client().Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer res.Body.Close()
				data, err := io.ReadAll(res.Body)
				if err != nil || res.StatusCode != 200 || strings.Count(string(data), "B_OK") != 1 {
					t.Fatalf("status=%d err=%v body=%s", res.StatusCode, err, data)
				}
			}
			request()
			expected := fmt.Sprintf("[A/shared@%d B/shared@%d]", received.UnixMilli(), received.UnixMilli())
			if fmt.Sprint(calls) != expected {
				t.Fatal(calls, expected)
			}
			health := s.Store.ModelHealthSnapshot()
			if health["wb-cn"][model].CooldownUntil != deadline || health["backup"][model].CooldownUntil != 0 {
				t.Fatal(health)
			}
			if logs := s.Store.Logs(2); len(logs) != 1 || logs[0].Attempts != 2 || logs[0].Status != 200 {
				t.Fatal("incorrect settlement")
			}
			hasA := func(model string, want bool) {
				t.Helper()
				a, release, err := s.Store.AcquireAccountForKey("", model, map[string]bool{"backup": true}, key)
				defer release()
				if err != nil || (a != nil) != want || a != nil && a.ID != "wb-cn" {
					t.Fatal(model, want, a, err)
				}
			}
			setClock(time.Unix(1005, 0))
			hasA(model, false)
			hasA("workbuddy/cn/other", true)
			setClock(time.Unix(deadline-1, 0))
			request()
			hasA(model, false)
			if len(calls) != 3 || calls[2] != fmt.Sprintf("B/shared@%d", (deadline-1)*1000) {
				t.Fatal(calls)
			}
			setClock(time.Unix(deadline, 0))
			hasA(model, true)
		})
	}
}
