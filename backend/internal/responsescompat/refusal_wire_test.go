package apicompat

import (
	"slices"
	"testing"
)

func TestChatRefusalMessageParts(t *testing.T) {
	for _, tc := range []struct {
		name, text, reasoning, want string
	}{
		{"only", "", "", `[{"type":"refusal","refusal":"fixture reply"}]`},
		{"mixed", "preface", "", `[{"type":"output_text","text":"preface"},{"type":"refusal","refusal":"fixture reply"}]`},
		{"after_reasoning", "", "summary", `[{"type":"refusal","refusal":"fixture reply"}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var chat ChatCompletionsResponse
			decodeFixture(t, `{"choices":[{"message":{"role":"assistant","content":"`+tc.text+`","reasoning_content":"`+tc.reasoning+`","refusal":"fixture reply"},"finish_reason":"stop"}]}`, &chat)
			resp := ChatCompletionsResponseToResponses(&chat, "fixture", nil, nil, false, nil)
			item := resp.Output[len(resp.Output)-1]
			if resp.Status != "completed" || item.Type != "message" || item.Status != "completed" || string(encodeFixture(t, item.Content)) != tc.want {
				t.Fatalf("unexpected response: %s", encodeFixture(t, resp))
			}
		})
	}
}

func TestChatRefusalStreamWire(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		deltas                    []string
		outputIndex, contentIndex int
	}{
		{"only", []string{`{"refusal":"fixture "}`, `{"refusal":"reply"}`}, 0, 0},
		{"mixed", []string{`{"reasoning_content":"summary"}`, `{"content":"preface","refusal":"fixture "}`, `{"refusal":"reply"}`}, 1, 1},
		{"late_text", []string{`{"refusal":"fixture "}`, `{"content":"preface"}`, `{"refusal":"reply"}`}, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var events []ResponsesStreamEvent
			state := NewChatCompletionsToResponsesStreamState("fixture")
			for _, delta := range tc.deltas {
				var chunk ChatCompletionsChunk
				decodeFixture(t, `{"choices":[{"delta":`+delta+`}]}`, &chunk)
				events = append(events, ChatCompletionsChunkToResponsesEvents(&chunk, state)...)
			}
			events = append(events, FinalizeChatCompletionsResponsesStream(state)...)
			var phases, fragments []string
			var messageID string
			var itemParts []ResponsesContentPart
			for i, event := range events {
				raw := encodeFixture(t, event)
				var wire ResponsesStreamEvent
				decodeFixture(t, string(raw), &wire)
				if wire.SequenceNumber != i {
					t.Fatal("sequence", string(raw))
				}
				switch wire.Type {
				case "response.output_item.added", "response.output_item.done":
					if wire.Item.Type != "message" {
						continue
					}
					if wire.Type == "response.output_item.added" {
						messageID = wire.Item.ID
					} else {
						if wire.Item.ID != messageID || wire.Item.Status != "completed" {
							t.Fatal(string(raw))
						}
						itemParts = wire.Item.Content
						phases = append(phases, "item.done")
					}
					continue
				case "response.content_part.added", "response.content_part.done":
					if wire.Part.Type != "refusal" {
						continue
					}
					var part struct{ Part map[string]string }
					decodeFixture(t, string(raw), &part)
					want := ""
					if wire.Type == "response.content_part.done" {
						want = "fixture reply"
					}
					if got, ok := part.Part["refusal"]; !ok || got != want || len(part.Part) != 2 {
						t.Fatal(string(raw))
					}
				case "response.refusal.delta":
					fragments = append(fragments, wire.Delta)
				case "response.refusal.done":
					if wire.Refusal != "fixture reply" {
						t.Fatal(string(raw))
					}
				case "response.completed":
					if wire.Response.Status != "completed" || len(wire.Response.Output) <= tc.outputIndex {
						t.Fatal(string(raw))
					}
					item := wire.Response.Output[tc.outputIndex]
					if item.ID != messageID || item.Status != "completed" || len(item.Content) != tc.contentIndex+1 || item.Content[tc.contentIndex].Type != "refusal" || item.Content[tc.contentIndex].Refusal != "fixture reply" ||
						string(encodeFixture(t, item.Content)) != string(encodeFixture(t, itemParts)) {
						t.Fatal(string(raw))
					}
					if tc.contentIndex == 1 && (item.Content[0].Type != "output_text" || item.Content[0].Text != "preface") {
						t.Fatal(string(raw))
					}
					phases = append(phases, "completed")
					continue
				default:
					continue
				}
				var indices struct {
					OutputIndex  *int `json:"output_index"`
					ContentIndex *int `json:"content_index"`
				}
				decodeFixture(t, string(raw), &indices)
				if messageID == "" || wire.ItemID != messageID || indices.OutputIndex == nil || *indices.OutputIndex != tc.outputIndex || indices.ContentIndex == nil || *indices.ContentIndex != tc.contentIndex {
					t.Fatal(string(raw))
				}
				phases = append(phases, wire.Type)
			}
			want := []string{"response.content_part.added", "response.refusal.delta", "response.refusal.delta", "response.refusal.done", "response.content_part.done", "item.done", "completed"}
			if !slices.Equal(phases, want) || !slices.Equal(fragments, []string{"fixture ", "reply"}) {
				t.Fatal(phases, fragments)
			}
		})
	}
}
