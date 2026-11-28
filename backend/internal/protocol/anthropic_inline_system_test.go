package protocol

import (
	"encoding/json"
	"testing"
)

func TestClaudeCodeInlineSystem(t *testing.T) {
	var req Request
	if err := json.Unmarshal([]byte(`{"system":"top","messages":[{"role":"user","content":"hi"},{"role":"system","content":" tools "},{"role":"assistant","content":"hello"},{"role":"system","content":[{"type":"text","text":"one"},{"type":"text","text":"two"}]}]}`), &req); err != nil {
		t.Fatal(err)
	}
	out, err := ToOpenAI(&req, "m")
	if err != nil {
		t.Fatal(err)
	}
	jsonEq(t, out["messages"], `[{"role":"system","content":"top"},{"role":"user","content":"hi"},{"role":"system","content":" tools "},{"role":"assistant","content":"hello"},{"role":"system","content":"one\ntwo"}]`)
	for _, raw := range []string{`null`, `[{"type":"image"}]`, `[{"type":"tool_use"}]`, `[{"type":"text","text":null}]`} {
		if _, err := MessageToOpenAI(Message{Role: "system", Content: json.RawMessage(raw)}); err == nil {
			t.Fatal(raw)
		}
	}
}
