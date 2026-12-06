package kiro

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestImageOnlyTurnKeepsWireShapeInHistory(t *testing.T) {
	var input []map[string]json.RawMessage
	if err := json.Unmarshal([]byte(`[{"role":"system","content":"describe"},{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/png;base64,YWJj"}}]},{"role":"assistant","content":"seen"},{"role":"user","content":"next"}]`), &input); err != nil {
		t.Fatal(err)
	}
	_, first, err := encodeTurns(input[:2], "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	history, next, err := encodeTurns(input, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 || len(first.User.Images) != 1 || first.User.Content != "[system]\ndescribe\n[/system]\n\nImage provided." || string(rawJSON(first)) != string(rawJSON(history[0])) || next.User.Content != "next" {
		t.Fatalf("first=%s history=%s next=%s", rawJSON(first), rawJSON(history), rawJSON(next))
	}
}

func TestHistoricalReasoningDoesNotBecomeAssistantText(t *testing.T) {
	var input []map[string]json.RawMessage
	if err := json.Unmarshal([]byte(`[{"role":"user","content":"read"},{"role":"assistant","content":null,"reasoning_content":"PRIVATE_REASONING","tool_calls":[{"id":"call_1","type":"function","function":{"name":"read","arguments":"{\"id\":9007199254740993}"}}]},{"role":"tool","tool_call_id":"call_1","content":"RESULT"},{"role":"assistant","content":"literal <thinking> text","reasoning_content":"PRIVATE_REASONING"},{"role":"user","content":"next"}]`), &input); err != nil {
		t.Fatal(err)
	}
	history, current, err := encodeTurns(input, "model", nil)
	if err != nil {
		t.Fatal(err)
	}
	wire := string(rawJSON(history))
	if strings.Contains(wire, "PRIVATE_REASONING") || !strings.Contains(wire, "9007199254740993") || !strings.Contains(wire, "RESULT") || history[1].Assistant.Content != " " || history[3].Assistant.Content != "literal <thinking> text" || current.User.Content != "next" {
		t.Fatal(wire)
	}
}
