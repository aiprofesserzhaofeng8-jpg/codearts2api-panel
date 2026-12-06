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
	if last.Type != "response.completed" || last.Response.Status != "incomplete" || len(last.Response.Output) != 1 || last.Response.Output[0].Status != "incomplete" || last.Response.Output[0].ID != id || last.Response.Output[0].Arguments != "{" {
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

func TestTerminalReasoningOnlyAndReservedIndex(t *testing.T) {
	for _, reserved := range []bool{false, true} {
		state := NewChatCompletionsToResponsesStreamState("fixture")
		var chunk ChatCompletionsChunk
		if err := json.Unmarshal([]byte(`{"choices":[{"delta":{"reasoning_content":"thinking"},"finish_reason":"stop"}]}`), &chunk); err != nil {
			t.Fatal(err)
		}
		ChatCompletionsChunkToResponsesEvents(&chunk, state)
		if reserved {
			state.allocOutputIndex()
		}
		events := FinalizeChatCompletionsResponsesStream(state)
		output := events[len(events)-1].Response.Output
		if len(output) != 2 || output[1].Type != "message" || output[1].Content[0].Text != "thinking" || output[0].Type != "reasoning" || output[0].ID != state.ReasoningItemID || output[0].Summary[0].Text != "thinking" {
			t.Fatalf("reserved=%t output=%+v", reserved, output)
		}
	}
}

func TestDeferredToolAnnouncementAndTerminalID(t *testing.T) {
	for _, lateID := range []string{"", "upstream-id"} {
		state := NewChatCompletionsToResponsesStreamState("fixture")
		push := func(raw string) []ResponsesStreamEvent {
			var c ChatCompletionsChunk
			if err := json.Unmarshal([]byte(raw), &c); err != nil {
				t.Fatal(err)
			}
			return ChatCompletionsChunkToResponsesEvents(&c, state)
		}
		first := push(`{"choices":[{"delta":{"tool_calls":[{"index":4,"function":{"name":"lookup","arguments":"{"}}]}}]}`)
		for _, e := range first {
			if e.Type == "response.output_item.added" {
				t.Fatal("premature tool announcement")
			}
		}
		events := push(`{"choices":[{"delta":{"content":"visible"}}]}`)
		if lateID != "" {
			events = append(events, push(`{"choices":[{"delta":{"tool_calls":[{"index":4,"id":"upstream-id"}]}}]}`)...)
		}
		events = append(events, push(`{"choices":[{"delta":{},"finish_reason":"content_filter"}]}`)...)
		events = append(events, FinalizeChatCompletionsResponsesStream(state)...)
		var announced []string
		var callID string
		for _, e := range events {
			switch e.Type {
			case "response.function_call_arguments.done":
				t.Fatal("incomplete call finalized")
			case "response.output_item.added":
				announced = append(announced, e.Item.ID)
				if e.Item.Type == "function_call" {
					callID = e.Item.CallID
				}
			}
		}
		last := events[len(events)-1]
		if last.Type != "response.completed" || last.Response.Status != "incomplete" || len(announced) != 2 || len(last.Response.Output) != 2 {
			t.Fatal(last, announced)
		}
		for i, item := range last.Response.Output {
			if item.ID != announced[i] {
				t.Fatalf("position %d has ID %q, announced %q", i, item.ID, announced[i])
			}
		}
		tool := last.Response.Output[1]
		if tool.Status != "incomplete" || tool.Arguments != "{" || callID == "" || tool.CallID != callID || lateID != "" && callID != lateID {
			t.Fatal(tool, callID)
		}
	}
}

func TestCompleteArgumentsAtCutoff(t *testing.T) {
	for _, reason := range []string{"length", "content_filter"} {
		for _, tc := range []struct {
			args             string
			custom, complete bool
		}{
			{"{}", false, true}, {"", false, false}, {"{", false, false},
			{`{"input":""}`, true, true}, {`{"input":"hello"}`, true, true},
			{`{}`, true, false}, {`{"input":null}`, true, false}, {`{"input":3}`, true, false},
		} {
			state := NewChatCompletionsToResponsesStreamState("fixture")
			state.CustomTools = map[string]bool{"lookup": tc.custom}
			call := ChatToolCall{ID: "fixture", Function: ChatFunctionCall{Name: "lookup", Arguments: tc.args}}
			chunk := ChatCompletionsChunk{Choices: []ChatChunkChoice{{Delta: ChatDelta{ToolCalls: []ChatToolCall{call}}}}}
			ChatCompletionsChunkToResponsesEvents(&chunk, state)
			state.FinishReason = reason
			events := FinalizeChatCompletionsResponsesStream(state)
			last := events[len(events)-1]
			expectedReason := map[string]string{"length": "max_output_tokens", "content_filter": "content_filter"}[reason]
			if last.Response.IncompleteDetails == nil || last.Response.IncompleteDetails.Reason != expectedReason {
				t.Fatal(last.Response)
			}
			doneEvent := "response.function_call_arguments.done"
			if tc.custom {
				doneEvent = "response.custom_tool_call_input.done"
			}
			done := 0
			for _, e := range events {
				if e.Type == doneEvent {
					done++
				}
			}
			if last.Type != "response.completed" || last.Response.Status != "incomplete" || len(last.Response.Output) != 1 || (last.Response.Output[0].Status == "completed") != tc.complete || (done == 1) != tc.complete || done > 1 {
				t.Fatalf("%s args=%q custom=%t done=%d last=%+v", reason, tc.args, tc.custom, done, last.Response)
			}
			buffered := chatMessageToResponsesOutput(ChatMessage{ToolCalls: []ChatToolCall{call}}, state.CustomTools, nil, false, nil, true)
			if tc.complete && (len(buffered) != 1 || buffered[0].Status != "completed") || !tc.complete && len(buffered) != 0 {
				t.Fatal(buffered)
			}
		}
	}
}

func TestToolSearchAtCutoff(t *testing.T) {
	for _, tc := range []struct {
		args  string
		valid bool
	}{
		{`{"query":"files","limit":3}`, true}, {`{"query":""}`, true}, {`{}`, false},
		{`{"query":null}`, false}, {`{"query":"files","limit":1.5}`, false}, {`[]`, false}, {`{"query":`, false},
	} {
		state := NewChatCompletionsToResponsesStreamState("fixture")
		state.ToolSearchDeclared = true
		call := ChatToolCall{ID: "search", Function: ChatFunctionCall{Name: toolSearchProxyName, Arguments: tc.args}}
		delta := ChatDelta{ToolCalls: []ChatToolCall{call}}
		ChatCompletionsChunkToResponsesEvents(&ChatCompletionsChunk{Choices: []ChatChunkChoice{{Delta: delta}}}, state)
		state.FinishReason = "length"
		events := FinalizeChatCompletionsResponsesStream(state)
		for _, e := range events {
			if e.Type == "response.function_call_arguments.done" {
				t.Fatal("tool_search uses output_item.done")
			}
		}
		last := events[len(events)-1]
		item := last.Response.Output[0]
		if last.Type != "response.completed" || last.Response.Status != "incomplete" || item.Type != "tool_search_call" || (item.Status == "completed") != tc.valid {
			t.Fatal(tc, last)
		}
		buffered := chatMessageToResponsesOutput(ChatMessage{ToolCalls: []ChatToolCall{call}}, nil, nil, true, nil, true)
		if tc.valid && (len(buffered) != 1 || buffered[0].Status != "completed") || !tc.valid && len(buffered) != 0 {
			t.Fatal(tc, buffered)
		}
	}
}
