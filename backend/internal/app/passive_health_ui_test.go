package app_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"codearts2api/internal/app"
	"codearts2api/internal/config"
	"codearts2api/internal/storage"
	"codearts2api/internal/usage"
)

func TestPassiveHealthBrowser(t *testing.T) {
	if os.Getenv("CODEARTS_HEALTH_BROWSER") != "1" {
		t.Skip("isolated browser acceptance")
	}
	path := filepath.Join(t.TempDir(), "state.json")
	st, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	const password = "synthetic-health-admin"
	if err = st.UpdateSettings(func(s *config.Settings) { s.AdminPassword = password; s.AutoRefresh = false; s.AutoClaim = false }); err != nil {
		t.Fatal(err)
	}
	g, err := st.SaveGroup(storage.AccountGroup{Name: "G1"})
	if err != nil {
		t.Fatal(err)
	}
	if err = st.Save(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var state map[string]json.RawMessage
	if err = json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	ms := func(v int64) *int64 { return &v }
	attempt := func(n int, src string, status int) usage.RequestAttempt {
		return usage.RequestAttempt{Number: n, Model: src + "/cn/shared", Status: status}
	}
	records := []usage.LogEntry{
		{GroupID: g.ID, Attempts: 1, Status: 200, LatencyMS: 300, Stream: true, FirstTokenMS: ms(100), AttemptDetails: []usage.RequestAttempt{attempt(1, "A", 200)}},
		{GroupID: g.ID, Attempts: 2, Status: 200, LatencyMS: 900, Stream: true, FirstTokenMS: ms(400), AttemptDetails: []usage.RequestAttempt{attempt(1, "A", 429), attempt(2, "B", 200)}},
		{GroupID: "G2", Attempts: 1, Status: 502, LatencyMS: 1200, AttemptDetails: []usage.RequestAttempt{attempt(1, "A", 502)}},
		{GroupID: "G2", Attempts: 1, Status: 200, LatencyMS: 500, AttemptDetails: []usage.RequestAttempt{attempt(1, "B", 200)}},
		{Status: 503, LatencyMS: 20}, {ClientRejected: true, Status: 400},
	}
	for i := range records {
		records[i].Time = now - 7200
		records[i].RequestKind = "inference"
	}
	for i := 0; i < 11; i++ {
		records = append(records, usage.LogEntry{Time: now - 2*86400, RequestKind: "summary", Status: 200, Attempts: 1, AttemptDetails: []usage.RequestAttempt{attempt(1, fmt.Sprint("old", i), 200)}})
	}
	var history bytes.Buffer
	history.WriteByte('[')
	for i := len(records); i < usage.MaxUsageRecords; i++ {
		fmt.Fprintf(&history, `{"time":%d},`, now-2*86400)
	}
	raw, err := json.Marshal(records)
	if err != nil {
		t.Fatal(err)
	}
	history.Write(raw[1:])
	state["usage_records"] = history.Bytes()
	state["usage_history_initialized"] = json.RawMessage("true")
	data, err = json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	st, err = storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := app.Build(st)
	if err != nil {
		t.Fatal(err)
	}
	appServer := httptest.NewServer(srv.Handler())
	defer appServer.Close()
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", filepath.Join(root, "scripts/passive-health-smoke.cjs"))
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "CODEARTS_TEST_BASE="+appServer.URL, "CODEARTS_TEST_ADMIN_PASSWORD="+password, "NODE_PATH="+filepath.Join(root, "frontend/node_modules"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if len(st.UsageSnapshot()) != usage.MaxUsageRecords || len(st.Logs(1)) != 0 {
		t.Fatal("page read changed request history")
	}
}
