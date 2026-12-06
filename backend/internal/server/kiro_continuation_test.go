package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"codearts2api/internal/protocol"
	"codearts2api/internal/storage"
)

// Feed the actual SSE calls back into the next Chat request, including two
// interleaved calls returned in the third turn.
func TestKiroParallelToolContinuation(t *testing.T) {
	type result struct {
		ID      string `json:"toolUseId"`
		Content []struct{ Text string }
	}
	type user struct {
		Content string
		Context struct {
			Results []result `json:"toolResults"`
		} `json:"userInputMessageContext"`
	}
	type item struct {
		User      *user `json:"userInputMessage"`
		Assistant *struct {
			Content string
			Tools   []struct {
				ID    string `json:"toolUseId"`
				Input struct{ Number json.Number }
			} `json:"toolUses"`
		} `json:"assistantResponseMessage"`
	}
	turn := 0
	rounds := [][]string{{"one"}, {"two"}, {"three", "four"}}
	expected := map[string]string{"one": "first-result", "two": "second-result", "three": "red-739", "four": "blue-816"}
	s, key, c := nativeKiroServer(t, func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			State struct {
				History []item
				Current item `json:"currentMessage"`
			} `json:"conversationState"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			return
		}
		if len(payload.State.History) != 2*turn {
			t.Errorf("turn %d history size %d", turn, len(payload.State.History))
			return
		}
		for i := 0; i < turn; i++ {
			assistant := payload.State.History[i*2+1].Assistant
			user := payload.State.Current.User
			if i+1 < turn {
				user = payload.State.History[i*2+2].User
			}
			if assistant == nil || user == nil || len(assistant.Tools) != len(rounds[i]) || len(user.Context.Results) != len(rounds[i]) {
				t.Error("lost tool history", i)
				return
			}
			if assistant.Content == "" || user.Content != "Tool results provided." {
				w.Write(kiroFrame("contextUsageEvent", `{"contextUsagePercentage":7}`))
				return
			}
			for j, id := range rounds[i] {
				call, res := assistant.Tools[j], user.Context.Results[j]
				if call.ID != id || call.Input.Number.String() != "9007199254740993" || res.ID != id || len(res.Content) != 1 || res.Content[0].Text != expected[id] {
					t.Error("tool history mismatch", i, j)
					return
				}
			}
		}
		if turn == len(rounds) {
			results := payload.State.Current.User.Context.Results
			w.Write(kiroFrame("assistantResponseEvent", string(mustJSON(map[string]string{"content": results[0].Content[0].Text + " " + results[1].Content[0].Text}))))
		} else {
			for _, id := range rounds[turn] {
				w.Write(kiroFrame("toolUseEvent", fmt.Sprintf(`{"toolUseId":%q,"name":"read"}`, id)))
			}
			for j := len(rounds[turn]) - 1; j >= 0; j-- {
				w.Write(kiroFrame("toolUseEvent", fmt.Sprintf(`{"tool_use_id":%q,"input":{"number":9007199254740993},"stop":true}`, rounds[turn][j])))
			}
		}
		turn++
	})
	addKiro(t, s, c, "us-east-1", true)
	messages := []any{map[string]string{"role": "user", "content": "read markers"}}
	for n := 0; n <= len(rounds); n++ {
		body := map[string]any{"model": "kiro/us-east-1/kmodel", "stream": true, "messages": messages, "tools": []any{map[string]any{"type": "function", "function": map[string]any{"name": "read", "parameters": map[string]any{"type": "object"}}}}}
		w := responseRequest(s, key, "/v1/chat/completions", string(mustJSON(body)))
		var chunks [][]byte
		for line := range strings.SplitSeq(w.Body.String(), "\n") {
			if data, ok := strings.CutPrefix(line, "data: "); ok && data != "[DONE]" {
				chunks = append(chunks, []byte(data))
			}
		}
		agg, err := protocol.AggregateSSE(chunks)
		if err != nil || w.Code != 200 {
			t.Fatal(n, w.Code, err, w.Body.String())
		}
		var reply struct {
			Choices []struct {
				Message json.RawMessage
				Finish  string `json:"finish_reason"`
			}
		}
		if err := json.Unmarshal(agg, &reply); err != nil || len(reply.Choices) != 1 {
			t.Fatal(n, err)
		}
		choice := reply.Choices[0]
		if n == len(rounds) {
			if choice.Finish != "stop" || !strings.Contains(string(choice.Message), "red-739 blue-816") {
				t.Fatal(string(agg))
			}
			break
		}
		if choice.Finish != "tool_calls" {
			t.Fatal(string(agg))
		}
		messages = append(messages, choice.Message)
		for _, id := range rounds[n] {
			messages = append(messages, map[string]string{"role": "tool", "tool_call_id": id, "content": expected[id]})
		}
	}
	if turn != 4 {
		t.Fatal("unexpected upstream call count", turn)
	}
}

func TestKiroContextOnlyEndsOnce(t *testing.T) {
	for _, endpoint := range []string{"/v1/chat/completions", "/v1/messages", "/v1/responses"} {
		for _, stream := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/stream=%t", endpoint, stream), func(t *testing.T) {
				calls := 0
				s, key, c := nativeKiroServer(t, func(w http.ResponseWriter, r *http.Request) {
					calls++
					w.Write(kiroFrame("initial-response", `{}`))
					w.Write(kiroFrame("contextUsageEvent", `{"contextUsagePercentage":5.44}`))
					if calls > 1 {
						kiroComplete(w)
					}
				})
				addKiro(t, s, c, "us-east-1", true)
				s.Store.UpdateSettings(func(settings *storage.Settings) { settings.MaxRetries = 3 })
				b := map[string]any{"model": "kiro/us-east-1/kmodel", "stream": stream, "max_tokens": 64, "messages": []map[string]string{{"role": "user", "content": "test"}}}
				end := `"finish_reason":"stop"`
				switch endpoint {
				case "/v1/messages":
					end = `"stop_reason":"end_turn"`
				case "/v1/responses":
					delete(b, "messages")
					b["input"] = "test"
					end = `"status":"completed"`
				}
				body := string(mustJSON(b))
				w := responseRequest(s, key, endpoint, body)
				log := s.Store.Logs(1)[0]
				if w.Code != 200 || calls != 1 || log.Attempts != 1 || log.Status != 200 || log.Usage.Known || !strings.Contains(w.Body.String(), end) {
					t.Fatalf("HTTP %d, calls %d, log attempts %d, known %v: %s", w.Code, calls, log.Attempts, log.Usage.Known, w.Body.String())
				}
				next := responseRequest(s, key, endpoint, body)
				if next.Code != 200 || calls != 2 || !strings.Contains(next.Body.String(), "KIRO_COMPLETE") {
					t.Fatal("next turn", calls, next.Code, next.Body.String())
				}
			})
		}
	}
}
