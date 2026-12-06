package apicompat

import (
	"encoding/json"
	"testing"
)

func TestTruncatedToolRemainsIncomplete(t *testing.T) {
	state := NewChatCompletionsToResponsesStreamState("fixture")
	var chunk ChatCompletionsChunk
	if err := json.Unmarshal([]byte(`{"choices":[{"delta":{"tool_calls":[{"index":2,"id":"real","type":"function","function":{"name":"lookup","arguments":"{"}}]},"finish_reason":"length"}]}`), &chunk); err != nil {
		t.Fatal(err)
	}
	events := ChatCompletionsChunkToResponsesEvents(&chunk, state)
	if err := state.ValidateToolCallArguments(); err != nil {
		t.Fatal(err)
	}
	events = append(events, FinalizeChatCompletionsResponsesStream(state)...)
	var id string
	for _, e := range events {
		switch e.Type {
		case "response.output_item.added":
			id = e.Item.ID
		case "response.function_call_arguments.done":
			t.Fatal("truncated arguments finalized")
		case "response.output_item.done":
			if e.Item.Status != "incomplete" || e.Item.ID != id {
				t.Fatal(e.Item)
			}
		}
	}
	last := events[len(events)-1]
	if last.Type != "response.incomplete" || len(last.Response.Output) != 1 || last.Response.Output[0].Status != "incomplete" || last.Response.Output[0].ID != id || last.Response.Output[0].Arguments != "{" {
		t.Fatal(last)
	}
}

func TestTerminalOutputMatchesAnnouncedIndices(t *testing.T) {
	state := NewChatCompletionsToResponsesStreamState("fixture")
	indices := map[int]string{}
	for _, data := range []string{
		`{"choices":[{"delta":{"tool_calls":[{"index":1,"id":"c","function":{"name":"one","arguments":"{}"}}]}}]}`,
		`{"choices":[{"delta":{"content":"text after tool"},"finish_reason":"stop"}]}`,
	} {
		var chunk ChatCompletionsChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			t.Fatal(err)
		}
		for _, e := range ChatCompletionsChunkToResponsesEvents(&chunk, state) {
			if e.Type == "response.output_item.added" {
				indices[e.OutputIndex] = e.Item.ID
			}
		}
	}
	events := FinalizeChatCompletionsResponsesStream(state)
	output := events[len(events)-1].Response.Output
	if len(output) != 2 {
		t.Fatalf("output=%+v", output)
	}
	for i, item := range output {
		if item.ID != indices[i] {
			t.Fatalf("index %d ID=%s, announced %s", i, item.ID, indices[i])
		}
	}
}
