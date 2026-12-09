package apicompat

import (
	"encoding/json"
	"testing"
)

func decodeFixture(t *testing.T, raw string, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(raw), v); err != nil {
		t.Fatal(err)
	}
}
func encodeFixture(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// Follow two signed calls through the actual JSON wire and back into Chat history.
// Results arrive in reverse order. Their association must survive replay by ID.
func TestLocalParallelToolHistory(t *testing.T) {
	const metadataA = `{"sig":"one","index":9007199254740993}`
	const metadataB = `{"sig":"two"}`
	const a = `{"index":0,"id":"call-A","type":"function","function":{"name":"lookup","arguments":"{\"n\":9007199254740993}"},"extra_content":` + metadataA + `}`
	const b = `{"index":1,"id":"call-B","type":"function","function":{"name":"stat","arguments":"{}"},"extra_content":` + metadataB + `}`
	const fields = `"reasoning_details":` + opaqueDetails + `,"tool_calls":[` + a + `,` + b + `]`
	for _, mode := range []string{"buffered", "stream"} {
		t.Run(mode, func(t *testing.T) {
			var output []ResponsesOutput
			if mode == "buffered" {
				var chat ChatCompletionsResponse
				decodeFixture(t, `{"choices":[{"message":{"role":"assistant",`+fields+`},"finish_reason":"tool_calls"}]}`, &chat)
				output = ChatCompletionsResponseToResponses(&chat, "fixture", nil, nil, false, nil).Output
			} else {
				var chunk ChatCompletionsChunk
				decodeFixture(t, `{"choices":[{"index":0,"delta":{`+fields+`},"finish_reason":"tool_calls"}]}`, &chunk)
				state := NewChatCompletionsToResponsesStreamState("fixture")
				events := ChatCompletionsChunkToResponsesEvents(&chunk, state)
				events = append(events, FinalizeChatCompletionsResponsesStream(state)...)
				for _, e := range events {
					if e.Type == "response.output_item.done" {
						var wire ResponsesStreamEvent
						decodeFixture(t, string(encodeFixture(t, e)), &wire)
						if wire.Item == nil {
							t.Fatal("missing completed item")
						}
						output = append(output, *wire.Item)
					}
				}
			}
			if len(output) != 3 || output[0].Type != "reasoning" || output[1].CallID != "call-A" || output[2].CallID != "call-B" {
				t.Fatal("incorrect completed item order", output)
			}
			var history []json.RawMessage
			decodeFixture(t, string(encodeFixture(t, output)), &history)
			history = append(history, json.RawMessage(`{"type":"function_call_output","call_id":"call-B","output":"second"}`), json.RawMessage(`{"type":"function_call_output","call_id":"call-A","output":"first"}`))
			req, err := ResponsesToChatCompletionsRequest(&ResponsesRequest{Model: "fixture", Input: encodeFixture(t, history)})
			if err != nil {
				t.Fatal(err)
			}
			if len(req.Messages) != 3 {
				t.Fatalf("replayed messages: %v", req.Messages)
			}
			m := req.Messages[0]
			if m.Role != "assistant" || len(m.ToolCalls) != 2 {
				t.Fatal("assistant lost parallel reasoning history", m)
			}
			if string(encodeFixture(t, m.ReasoningDetails)) != opaqueDetails {
				t.Fatal("reasoning details changed on replay")
			}
			for i, want := range []struct{ id, name, args, extra string }{{"call-A", "lookup", `{"n":9007199254740993}`, metadataA}, {"call-B", "stat", "{}", metadataB}} {
				c := m.ToolCalls[i]
				if c.ID != want.id || c.Function.Name != want.name || c.Function.Arguments != want.args || string(c.ExtraContent) != want.extra {
					t.Fatal("tool replay", c)
				}
			}
			for i, want := range []struct{ id, text string }{{"call-A", `"first"`}, {"call-B", `"second"`}} {
				m := req.Messages[i+1]
				if m.Role != "tool" || m.ToolCallID != want.id || string(m.Content) != want.text {
					t.Fatal("result replay", m)
				}
			}
		})
	}
}

func TestReasoningDetailsOnTerminalWire(t *testing.T) {
	for _, tc := range []struct {
		name    string
		details []json.RawMessage
		want    string
	}{
		{"absent", nil, ""},
		{"empty", []json.RawMessage{}, ""},
		{"opaque", []json.RawMessage{json.RawMessage(`{"z":9007199254740993,"a":"fixture"}`)}, `[{"z":9007199254740993,"a":"fixture"}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := ResponsesOutput{Type: "reasoning", ID: "rs_fixture", Summary: []ResponsesSummary{}, ReasoningDetails: tc.details}
			for _, event := range []ResponsesStreamEvent{
				{Type: "response.output_item.done", Item: &item},
				{Type: "response.completed", Response: &ResponsesResponse{Output: []ResponsesOutput{item}}},
			} {
				var wire struct {
					Item     map[string]json.RawMessage
					Response struct{ Output []map[string]json.RawMessage }
				}
				decodeFixture(t, string(encodeFixture(t, event)), &wire)
				fields := wire.Item
				if event.Response != nil {
					fields = wire.Response.Output[0]
				}
				if got := string(fields["reasoning_details"]); got != tc.want {
					t.Errorf("%s item %s: reasoning_details = %q, want %q", event.Type, encodeFixture(t, fields), got, tc.want)
				}
			}
		})
	}
}
