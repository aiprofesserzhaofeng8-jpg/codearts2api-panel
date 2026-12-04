package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"

	"codearts2api/internal/catalog"
	"codearts2api/internal/config"
	"codearts2api/internal/provider"
)

func TestCodexCatalogNegotiation(t *testing.T) {
	s, key := unifiedAPIFixture(t)
	createUnifiedHTTP(t, s, "glm-5.3")
	grantFixtureAccounts(t, s.Store)
	var ordinary struct {
		Data []struct {
			ID      string
			Profile *struct{} `json:"client_profile"`
		}
	}
	w := nativeProfileGET(s, key, "/v1/models?client_version=")
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &ordinary) != nil || len(ordinary.Data) == 0 {
		t.Fatal("missing ordinary catalog", w.Code)
	}
	want := map[string]bool{}
	for _, m := range ordinary.Data {
		if m.Profile != nil {
			want[m.ID] = true
		}
	}
	path := "/v1/models?client_version=0.172.0"
	if w = nativeProfileGET(s, "invalid", path); w.Code != 401 {
		t.Fatalf("invalid key: %d", w.Code)
	}
	w = nativeProfileGET(s, key, path)
	var remote struct{ Models []struct{ Slug string } }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &remote) != nil || !want["glm-5.3"] || len(remote.Models) != len(want) {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, m := range remote.Models {
		if !want[m.Slug] {
			t.Fatal(m.Slug)
		}
		delete(want, m.Slug)
	}
	etag := w.Header().Get("ETag")
	req := httptest.NewRequest("GET", path, nil)
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("If-None-Match", etag)
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if etag == "" || w.Code != 304 || w.Body.Len() != 0 {
		t.Fatal("conditional GET", w.Code)
	}
}

func TestCodexCatalogEffort(t *testing.T) {
	e := catalog.ClientModel{Model: provider.Model{ID: "fixture", Source: "mapping", Reasoning: &provider.ReasoningCapability{
		Controls: map[provider.Protocol]provider.ReasoningControl{provider.ResponsesProtocol: {Status: "supported", EffortLevels: []string{"low", "high"}}}}},
		Policy: &config.ModelPolicy{ContextWindow: 32768, ReasoningPolicy: config.ReasoningPolicy{Mode: "validated", DefaultEffort: "high"}}}
	m := codexModel(e)
	rows := m["supported_reasoning_levels"].([]map[string]string)
	if len(rows) != 2 || rows[0]["effort"] != "low" || rows[1]["effort"] != "high" || *m["default_reasoning_level"].(*string) != "high" {
		t.Fatal(m)
	}
	e.Policy.ReasoningPolicy.Mode = "legacy"
	if len(codexModel(e)["supported_reasoning_levels"].([]map[string]string)) != 0 {
		t.Fatal("legacy model lists effort")
	}
}

// Optional contract test against the installed CLI. Only model discovery is served.
func TestCodexCatalogInstalledCLI(t *testing.T) {
	if os.Getenv("CODEARTS_TEST_CODEX") != "1" {
		t.Skip("requires installed Codex")
	}
	const model = "awsquick-catalog-fixture"
	const key = "catalog-fixture-key"
	read := make(chan bool, 1)
	source := catalog.ClientModel{Model: provider.Model{ID: model, Source: "mapping", Reasoning: &provider.ReasoningCapability{
		Controls: map[provider.Protocol]provider.ReasoningControl{provider.ResponsesProtocol: {Status: "supported", EffortLevels: []string{"low", "high"}}}}},
		Policy: &config.ModelPolicy{ContextWindow: 32768, ReasoningPolicy: config.ReasoningPolicy{Mode: "validated", DefaultEffort: "high"}}}
	source.Compatibility.Exportable = true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.URL.Query().Get("client_version") == "" || r.Header.Get("Authorization") != "Bearer "+key {
			http.Error(w, "unexpected request", 403)
			return
		}
		select {
		case read <- true:
		default:
		}
		serveCodexCatalog(w, r, []catalog.ClientModel{source})
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "codex", "-c", `model_provider="catalog_test"`, "-c", `model_providers.catalog_test.name="Fixture"`, "-c",
		fmt.Sprintf("model_providers.catalog_test.base_url=%q", srv.URL+"/v1"), "-c",
		fmt.Sprintf("model_providers.catalog_test.model_catalog_url=%q", srv.URL+"/v1/models"), "-c",
		`model_providers.catalog_test.env_key="CODEARTS_FIXTURE_KEY"`, "-c", "features.api_key_model_discovery=true", "app-server")
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "CODEX_HOME="+t.TempDir(), "CODEARTS_FIXTURE_KEY="+key)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { stdin.Close(); cancel(); cmd.Wait() }()
	dec := json.NewDecoder(stdout)
	request := func(payload string, id int) json.RawMessage {
		t.Helper()
		if _, err := fmt.Fprintln(stdin, payload); err != nil {
			t.Fatal(err)
		}
		for {
			var reply struct {
				ID     int
				Result json.RawMessage
				Error  json.RawMessage
			}
			if err := dec.Decode(&reply); err != nil {
				t.Fatal(err)
			}
			if reply.ID == id {
				if reply.Error != nil {
					t.Fatal(string(reply.Error))
				}
				return reply.Result
			}
		}
	}
	request(`{"id":1,"method":"initialize","params":{"clientInfo":{"name":"catalog-test","version":"1"}}}`, 1)
	payload := request(`{"id":2,"method":"model/list","params":{}}`, 2)
	var result struct {
		Data []struct {
			ID                        string
			DefaultReasoningEffort    string
			SupportedReasoningEfforts []struct{ ReasoningEffort string }
		}
	}
	if err := json.Unmarshal(payload, &result); err != nil {
		t.Fatal(err)
	}
	select {
	case <-read:
	default:
		t.Fatal("Codex did not request the remote catalog")
	}
	for _, m := range result.Data {
		if m.ID == model && m.DefaultReasoningEffort == "high" && len(m.SupportedReasoningEfforts) == 2 &&
			m.SupportedReasoningEfforts[0].ReasoningEffort == "low" && m.SupportedReasoningEfforts[1].ReasoningEffort == "high" {
			return
		}
	}
	t.Fatalf("expected model and its two efforts, got %s", payload)
}

func TestCodexCompactionUsesModelBudget(t *testing.T) {
	for _, tc := range []struct{ window, trigger, want int }{
		{1048576, 978944, 978944}, {1000000, 980000, 950000}, {65536, 45000, 45000},
	} {
		p := config.ModelPolicy{ContextWindow: tc.window, TriggerTokens: tc.trigger}
		row := codexModel(catalog.ClientModel{Policy: &p})
		if row["auto_compact_token_limit"] != tc.want {
			t.Fatalf("window %d: %v", tc.window, row["auto_compact_token_limit"])
		}
	}
}
