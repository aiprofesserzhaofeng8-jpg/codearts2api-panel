package protocol

import (
	"testing"
)

func TestNativeCapabilityInspection(t *testing.T) {
	for _, tc := range []struct {
		p    string
		body string
		want Requirements
	}{
		{"anthropic", `{"max_tokens":100,"messages":[{"role":"user","content":[{"type":"tool_result","content":[{"type":"image","source":{}}]}]}]}`, Requirements{Image: true, Tools: true, MaxOutput: 100}},
		{"responses", `{"max_output_tokens":200,"input":[{"type":"function_call","arguments":"{\"type\":\"image\"}"}]}`, Requirements{Tools: true, MaxOutput: 200}},
		{"responses", `{"input":[{"role":"user","content":[{"type":"input_image","image_url":"fixture"}]}]}`, Requirements{Image: true}},
		{"chat_completions", `{"messages":[{"role":"user","content":"image"}],"tools":[{"parameters":{"type":"image"}}]}`, Requirements{Tools: true}},
	} {
		got, err := InspectRequirements([]byte(tc.body), tc.p)
		if err != nil || got != tc.want {
			t.Fatalf("%s: %+v %v", tc.p, got, err)
		}
	}
}

func TestStreamingClientFunctions(t *testing.T) {
	for _, tc := range []struct {
		name, protocol, body string
		want                 bool
	}{
		{"chat definition", "chat_completions", `{"stream":true,"messages":[],"tools":[{"type":"function","function":{"name":"read"}}]}`, true},
		{"chat result only", "chat_completions", `{"stream":true,"messages":[{"role":"tool","tool_call_id":"a","content":"ok"}]}`, true},
		{"messages result only", "anthropic", `{"stream":true,"messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"a","content":"ok"}]}]}`, true},
		{"messages definition", "anthropic", `{"stream":true,"messages":[],"tools":[{"name":"read","input_schema":{"type":"object"}}]}`, true},
		{"responses string input", "responses", `{"stream":true,"input":"hi","tools":[{"type":"function","name":"read"}]}`, true},
		{"responses result only", "responses", `{"stream":true,"input":[{"type":"function_call_output","call_id":"a","output":"ok"}]}`, true},
		{"hosted search", "anthropic", `{"stream":true,"messages":[],"tools":[{"type":"web_search_20250305","name":"web_search"}]}`, false},
		{"mixed tools", "responses", `{"stream":true,"input":"hi","tools":[{"type":"function","name":"read"},{"type":"web_search"}]}`, false},
		{"hosted history", "responses", `{"stream":true,"input":[{"type":"web_search_call"},{"type":"function_call_output"}]}`, false},
		{"custom history", "responses", `{"stream":true,"input":[{"type":"custom_tool_call_output"}]}`, false},
		{"blocking request", "chat_completions", `{"messages":[{"role":"tool","content":"ok"}]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := InspectRequirements([]byte(tc.body), tc.protocol)
			if err != nil || !got.Tools || got.StreamingFunctions != tc.want {
				t.Fatal(got, err)
			}
		})
	}
}
