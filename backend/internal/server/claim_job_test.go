package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"codearts2api/internal/jobs"
)

func TestAdminClaimJobSurvivesDisconnect(t *testing.T) {
	s := newAdminTestServer(t, "a", "b", "disabled")
	s.Store.SetAccountEnabled("disabled", false)
	s.BindClaimJobs(t.Context())
	const path = "/admin/api/claim"
	read := func() *httptest.ResponseRecorder {
		return adminProbeRequest(t, s, "GET", path+"/job", "")
	}
	if w := read(); w.Code != 200 || !json.Valid(w.Body.Bytes()) || w.Body.String() != "{\"job\":null}\n" {
		t.Fatalf("empty: %d %s", w.Code, w.Body)
	}
	var calls atomic.Int32
	started := make(chan int32, 4)
	proceed := make(chan struct{}, 2)
	s.Up.HTTP = &http.Client{Transport: probeRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		n := calls.Add(1)
		if n <= 2 {
			started <- n
			select {
			case <-r.Context().Done():
				return nil, r.Context().Err()
			case <-proceed:
			}
		}
		return probeFakeResponse(r, 200, `{"code":0,"data":{"items":[]}}`), nil
	})}
	decode := func(w *httptest.ResponseRecorder, status int) jobs.ClaimJob {
		t.Helper()
		var job jobs.ClaimJob
		if w.Code != status || json.Unmarshal(w.Body.Bytes(), &job) != nil || job.Total != 2 || job.ID == "" || job.Results == nil {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return job
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req := httptest.NewRequestWithContext(ctx, "POST", path, nil)
	req.Host, req.RemoteAddr = "127.0.0.1:10087", "127.0.0.1:12345"
	req.AddCookie(fixtureAdminCookie(s))
	w := httptest.NewRecorder()
	handler := s.Handler()
	returned := make(chan struct{})
	go func() {
		handler.ServeHTTP(w, req)
		close(returned)
	}()
	select {
	case <-returned:
	case <-time.After(3 * time.Second):
		t.Fatal("POST waited for upstream")
	}
	first := decode(w, 202)
	cancel()
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("account not started")
		}
		repeat := decode(adminProbeRequest(t, s, "POST", path, "{}"), 202)
		for _, job := range []jobs.ClaimJob{repeat, decode(read(), 200)} {
			if job.ID != first.ID || job.Status != "running" || job.Done != i || len(job.Results) != i || job.Succeeded != i || int(calls.Load()) != i+1 {
				t.Fatalf("step %d: %+v", i, job)
			}
		}
		proceed <- struct{}{}
	}
	for deadline := time.Now().Add(3 * time.Second); ; {
		last := decode(read(), 200)
		if last.Status == "completed" {
			rows, count := s.Rewards.Batch(t.Context(), s.Store.Accounts(), false, "", s.rewardOperations())
			if last.ID != first.ID || last.Done != len(rows) || last.Succeeded != count || count != 2 || calls.Load() != 4 {
				t.Fatalf("final: %+v, sync: %+v", last, rows)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("job did not finish")
		}
		time.Sleep(time.Millisecond)
	}
	single := adminProbeRequest(t, s, "POST", path, `{"id":"a"}`)
	var receipt map[string]any
	if single.Code != 200 || json.Unmarshal(single.Body.Bytes(), &receipt) != nil || receipt["job_id"] != nil || receipt["total"] != float64(1) || receipt["succeeded"] != float64(1) || receipt["ok"] != true || receipt["date"] == nil {
		t.Fatalf("single: %d %s", single.Code, single.Body)
	}
}
