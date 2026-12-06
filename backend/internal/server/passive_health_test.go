package server

import (
	"net/http"
	"testing"
	"time"

	"codearts2api/internal/storage"
	"codearts2api/internal/usage"
)

func TestPassiveHealthGroupPinnedDuringRequest(t *testing.T) {
	var changeGroup func()
	s, key, _ := nativeWBServer(t, func(w http.ResponseWriter, r *http.Request) {
		changeGroup()
		w.WriteHeader(429)
	})
	addWB(t, s, "cn", time.Now().Add(time.Hour).Unix())
	original := s.Store.Keys()[0].GroupID
	next, err := s.Store.SaveGroup(storage.AccountGroup{Name: "next"})
	if err != nil {
		t.Fatal(err)
	}
	changeGroup = func() {
		if err := s.Store.SetKeyGroupAndSave(key, next.ID); err != nil {
			t.Error(err)
		}
	}
	path := "/v1/chat/completions"
	w := responseRequest(s, key, path, recoveryBody(path, false))
	if w.Code != 429 {
		t.Fatal(w.Code, w.Body.String())
	}
	s.Store.DeleteKey(key)
	for _, group := range []string{original, next.ID} {
		stats := usage.PassiveHealth(s.Store.UsageSnapshot(), usage.HealthQuery{Group: group, To: time.Now().Unix()})
		if (stats.Final.Known == 1) != (group == original) {
			t.Fatal(group, stats)
		}
	}
}

func TestPassiveHealthAccess(t *testing.T) {
	s, _, g := mappedFixture(t, nil)
	createTestUser(t, s, "health-reader", g.ID)
	user := loginTestUser(t, s, "health-reader")
	for _, tc := range []struct {
		cookie *http.Cookie
		want   int
	}{{nil, 401}, {user, 403}} {
		w := userHTTP(s, tc.cookie, "GET", "/admin/api/logs/health", "")
		if w.Code != tc.want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}
