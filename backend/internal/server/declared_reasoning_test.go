package server

import (
	"bytes"
	"codearts2api/internal/config"
	"codearts2api/internal/provider"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestDeclaredReasoningPolicyAPI(t *testing.T) {
	s, key := unifiedAPIFixture(t)
	const raw = "trae/cn/minimax-m4"
	s.Reg.ReplaceProvider("trae", "cn", []provider.Model{{ID: "minimax-m4", Context: 32768, MaxOutput: 4096}})
	p := config.DefaultModelPolicies()["trae/cn/deepseek-v4.1-flash"]
	p.DeclaredEffortLevels = "low,medium,high"
	post := func(path string, body any) int {
		w := adminProbeRequest(t, s, "POST", path, string(mustJSON(body)))
		if w.Code >= 400 {
			t.Log(w.Body.String())
		}
		return w.Code
	}
	if status := post("/admin/api/model-policies", map[string]any{"model": raw, "policy": p, "expected_routing_revision": s.Store.UnifiedSnapshot().Revision}); status != 200 {
		t.Fatal(status)
	}
	body := unifiedCreateBody(s, "minimax-m4")
	body["sources"] = []config.ModelSource{{ID: raw, Enabled: true}}
	body["client_policy"] = map[string]any{"inherit_limits": true, "reasoning_policy": map[string]string{"mode": "legacy"}, "declared_effort_levels": []string{"high"}}
	before, err := os.ReadFile(s.Store.Path())
	if err != nil {
		t.Fatal(err)
	}
	w := adminProbeRequest(t, s, "POST", "/admin/api/unified-models", string(mustJSON(body)))
	if w.Code != 409 || !strings.Contains(w.Body.String(), "model_policy_conflict") || !strings.Contains(w.Body.String(), "继承来源限额的统一模型请在精确来源上声明思考档位") {
		t.Fatal(w.Code, w.Body.String())
	}
	after, err := os.ReadFile(s.Store.Path())
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("rejection changed snapshot")
	}
	body["client_policy"] = nil
	if status := post("/admin/api/unified-models", body); status != 201 {
		t.Fatal(status)
	}
	grantFixtureAccounts(t, s.Store)
	markModelsFresh(s)
	w = nativeProfileGET(s, key, "/v1/models")
	var listing struct {
		Data []struct {
			ID        string
			Reasoning struct {
				Mode       string
				Capability *provider.ReasoningCapability
			} `json:"reasoning_control"`
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listing); err != nil {
		t.Fatal(err)
	}
	for _, row := range listing.Data {
		if row.ID == "minimax-m4" {
			c := row.Reasoning.Capability
			if c == nil {
				t.Fatal(row)
			}
			ctrl := c.Controls[provider.ChatProtocol]
			if ctrl.Status != "declared" || strings.Join(ctrl.EffortLevels, ",") != "low,medium,high" || ctrl.Evidence.Kind != "admin_declared" || row.Reasoning.Mode != "legacy" || c.Supports(provider.ReasoningIntent{Present: true, Protocol: provider.ChatProtocol, Effort: "high"}) {
				t.Fatal(ctrl)
			}
			return
		}
	}
	t.Fatal("missing unified discovery row")
}
