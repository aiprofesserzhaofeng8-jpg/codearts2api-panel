package responsewire

import (
	"codearts2api/internal/protocol"
	"encoding/json"
	"strings"
	"testing"
)

func TestReconcileMixedSnapshot(t *testing.T) {
	for _, tc := range []struct {
		name, snapshot string
		wantErr        bool
	}{
		{"prefix", `[{"type":"reasoning","id":"r","summary":[{"type":"summary_text","text":"reason"}]},{"type":"message","id":"m","content":[{"type":"output_text","text":"hello"},{"type":"refusal","refusal":"declined"}]},{"type":"function_call","id":"f","call_id":"c","name":"lookup","arguments":"{\"n\":9007199254740993}"}]`, false},
		{"text conflict", `[{"type":"reasoning","id":"r","summary":[{"type":"summary_text","text":"REASON"}]}]`, true},
		{"item conflict", `[{"type":"message","id":"m","content":[{"type":"output_text","text":"hello"}]}]`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := []string{
				`{"type":"response.reasoning_summary_text.delta","item_id":"r","output_index":0,"delta":"reason"}`,
				`{"type":"response.output_text.delta","item_id":"m","output_index":1,"delta":"he"}`,
				`{"type":"response.output_item.added","output_index":2,"item":{"type":"function_call","id":"f","call_id":"c","name":"lookup"}}`,
				`{"type":"response.function_call_arguments.delta","item_id":"f","delta":"{"}`,
				`{"type":"response.completed","response":{"status":"completed","output":` + tc.snapshot + `}}`,
			}
			var chunks [][]byte
			err := Decode(t.Context(), strings.NewReader("data: "+strings.Join(events, "\n\ndata: ")+"\n\n"), "test", "fixture", func(b []byte) error { chunks = append(chunks, b); return nil })
			if tc.wantErr {
				if err == nil {
					t.Fatal("accepted conflicting final snapshot")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			reply, err := protocol.AggregateSSE(chunks)
			if err != nil {
				t.Fatal(err)
			}
			var result struct {
				Choices []struct {
					Message struct {
						Content, Refusal string
						Reasoning        string                                          `json:"reasoning_content"`
						Calls            []struct{ Function struct{ Arguments string } } `json:"tool_calls"`
					}
				}
			}
			if json.Unmarshal(reply, &result) != nil || len(result.Choices) != 1 {
				t.Fatal(string(reply))
			}
			m := result.Choices[0].Message
			if m.Content != "hello" || m.Reasoning != "reason" || m.Refusal != "declined" || len(m.Calls) != 1 || m.Calls[0].Function.Arguments != `{"n":9007199254740993}` {
				t.Fatal(string(reply))
			}
		})
	}
}
