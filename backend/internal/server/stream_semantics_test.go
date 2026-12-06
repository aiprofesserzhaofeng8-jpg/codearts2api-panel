package server

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"codearts2api/internal/chatwire"
	"codearts2api/internal/googlewire"
	"codearts2api/internal/messagewire"
	"codearts2api/internal/responsewire"
	"codearts2api/internal/storage"
)

func TestChatStreamSemanticCompletion(t *testing.T) {
	for _, kind := range []string{"workbuddy", "qoder"} {
		for _, stream := range []bool{true, false} {
			role := `{"choices":[{"index":0,"delta":{"role":"assistant"},"finish_reason":null}]}`
			stop := `{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`
			var s *Server
			var key, model string
			if kind == "workbuddy" {
				s, key, _ = nativeWBServer(t, func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprintf(w, "data: %s\n\ndata: %s\n\ndata: [DONE]\n\n", role, stop)
				})
				addWB(t, s, "cn", time.Now().Add(time.Hour).Unix())
				model = "workbuddy/cn/shared"
			} else {
				s, key, _ = nativeQoderServer(t, func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "text/event-stream")
					io.WriteString(w, qoderFrame(role)+"event: finish\ndata: {}\n\n")
				})
				addQoder(t, s, "cn")
				model = "qoder/cn/qmodel"
			}

			w := responseRequest(s, key, "/v1/chat/completions", fmt.Sprintf(`{"model":%q,"stream":%v,"messages":[{"role":"user","content":"hello"}]}`, model, stream))
			if w.Code != 502 || s.Store.Logs(1)[0].Status != 502 || strings.Contains(w.Body.String(), "chat.completion.chunk") {
				t.Errorf("%s stream=%v http=%d log=%d body=%s", kind, stream, w.Code, s.Store.Logs(1)[0].Status, strings.ReplaceAll(w.Body.String(), "\n", " "))
			}
		}
	}
	ctx := context.Background()
	cases := []struct {
		name   string
		frames []string
		decode func(io.Reader, func([]byte) error) error
	}{
		{"Google cutoff", []string{`{"candidates":[{"index":0,"finishReason":"MAX_TOKENS","content":{"parts":[]}}]}`}, func(r io.Reader, f func([]byte) error) error { return googlewire.Decode(ctx, r, "Google", "test", f) }},
		{"Messages refusal", []string{`{"type":"message_start","message":{"role":"assistant","id":"m","usage":{"input_tokens":2,"output_tokens":0}}}`, `{"type":"message_delta","delta":{"stop_reason":"refusal"},"usage":{"output_tokens":0}}`, `{"type":"message_stop"}`}, func(r io.Reader, f func([]byte) error) error { return messagewire.Decode(ctx, r, "test", "Claude", f) }},
		{"Responses cutoff", []string{`{"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[],"usage":{"input_tokens":2,"output_tokens":0}}}`}, func(r io.Reader, f func([]byte) error) error {
			return responsewire.Decode(ctx, r, "test", "ChatGPT", f)
		}},
		{"Responses mixed snapshot", []string{`{"type":"response.reasoning_summary_text.delta","delta":"thought"}`, `{"type":"response.completed","response":{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"final-marker"}]}]}}`}, func(r io.Reader, f func([]byte) error) error {
			return responsewire.Decode(ctx, r, "test", "ChatGPT", f)
		}},
		{"Chat truncated arguments", []string{`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_a","type":"function","function":{"name":"demo","arguments":"{"}}]},"finish_reason":"tool_calls"}]}`, "[DONE]"}, func(r io.Reader, f func([]byte) error) error { return chatwire.Decode(ctx, r, "Chat", f) }},
	}
	for _, tc := range cases {
		var in, out bytes.Buffer
		for _, f := range tc.frames {
			fmt.Fprintf(&in, "data: %s\n\n", f)
		}
		err := tc.decode(&in, func(b []byte) error { out.Write(b); return nil })
		want := map[string]string{"Google cutoff": "length", "Messages refusal": "content_filter", "Responses cutoff": "length", "Responses mixed snapshot": "final-marker"}[tc.name]
		if want == "" {
			if err == nil {
				t.Errorf("%s accepted malformed tool", tc.name)
			}
		} else if err != nil || !strings.Contains(out.String(), want) {
			t.Errorf("%s err=%v output=%s", tc.name, err, out.String())
		}
	}
}

func TestGatewayStreamSemanticCompletion(t *testing.T) {
	for _, kind := range []string{"codearts", "claude", "chatgpt-mixed", "chatgpt-limit"} {
		var s *Server
		var key, model string
		if kind == "codearts" {
			s, key, model, _ = providerPolicyServer(t, "codearts", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "data: "+`{"choices":[{"index":0,"delta":{"role":"assistant"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
			})
		} else {
			srv, k, g, a := subscriptionServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				switch kind {
				case "claude":
					subscriptionEvent(w, "message_start", map[string]any{"message": map[string]any{"role": "assistant", "usage": map[string]int{"input_tokens": 2, "output_tokens": 0}}})
					subscriptionEvent(w, "message_delta", map[string]any{"delta": map[string]string{"stop_reason": "refusal"}, "usage": map[string]int{"output_tokens": 0}})
					subscriptionEvent(w, "message_stop", map[string]any{})
				case "chatgpt-mixed":
					subscriptionEvent(w, "response.reasoning_summary_text.delta", map[string]string{"delta": "thought"})
					subscriptionEvent(w, "response.completed", map[string]any{"response": map[string]any{"status": "completed", "output": []any{map[string]any{"type": "message", "content": []map[string]string{{"type": "output_text", "text": "FINAL-MARKER"}}}}}})
				case "chatgpt-limit":
					subscriptionEvent(w, "response.incomplete", map[string]any{"response": map[string]any{"status": "incomplete", "output": []any{}, "incomplete_details": map[string]string{"reason": "max_output_tokens"}}})
				}
			})
			s, key = srv, k
			if kind == "claude" {
				addSubscription(t, s, a, true, time.Now().Add(time.Hour))
				model = "claude/global/actual-model"
			} else {
				addSubscription(t, s, g, true, time.Now().Add(time.Hour))
				model = "chatgpt/global/actual-model"
			}
		}
		w := responseRequest(s, key, "/v1/chat/completions", fmt.Sprintf(`{"model":%q,"stream":true,"messages":[{"role":"user","content":"hello"}]}`, model))
		wantStatus := 200
		marker := map[string]string{"claude": "content_filter", "chatgpt-mixed": "FINAL-MARKER", "chatgpt-limit": "length"}[kind]
		if kind == "codearts" {
			wantStatus = 502
		}
		if w.Code != wantStatus || s.Store.Logs(1)[0].Status != wantStatus || !strings.Contains(w.Body.String(), marker) {
			t.Errorf("%s HTTP=%d log=%d finalMarker=%t %s", kind, w.Code, s.Store.Logs(1)[0].Status, strings.Contains(w.Body.String(), "FINAL-MARKER"), strings.ReplaceAll(w.Body.String(), "\n", " "))
		}
	}
}

func TestMalformedFirstToolFrameReturnsHTTPError(t *testing.T) {
	const frame = `{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_bad","type":"function","function":{"name":"test","arguments":"{"}}]},"finish_reason":"tool_calls"}]}`
	s, key := responseTestServer(t, func(r *http.Request) (*http.Response, error) {
		return responseUpstream(r, "data: "+frame+"\n\ndata: [DONE]\n\n"), nil
	})
	w := responseRequest(s, key, "/v1/responses", `{"model":"test-model","input":"hi","stream":true}`)
	if w.Code != 502 || s.Store.Logs(1)[0].Status != 502 || strings.Contains(w.Body.String(), "event:") {
		t.Fatalf("HTTP=%d %s", w.Code, w.Body.String())
	}
}

func TestEmptyTurnRecoveryLeavesSingleSourceUsable(t *testing.T) {
	for _, kind := range []string{"kiro", "workbuddy", "qoder"} {
		for _, tc := range []struct {
			name               string
			empty, limit, want int
		}{
			{"recovers", 1, 3, 200}, {"bounded", 2, 3, 502}, {"one_slot", 1, 1, 502},
		} {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				var s *Server
				var key, model string
				calls := 0
				up := func(w http.ResponseWriter, r *http.Request) {
					calls++
					if kind == "kiro" {
						if calls <= tc.empty {
							w.Write(kiroFrame("assistantResponseEvent", `{"content":""}`))
						} else {
							kiroComplete(w)
						}
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					frame := `{"choices":[{"index":0,"delta":{"role":"assistant"}}]}`
					finish := `{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`
					if calls > tc.empty {
						frame = `{"choices":[{"index":0,"delta":{"content":"RECOVERED"}}]}`
					}
					if kind == "qoder" {
						io.WriteString(w, qoderFrame(frame)+"event: finish\ndata: {}\n\n")
						return
					}
					fmt.Fprintf(w, "data: %s\n\ndata: %s\n\ndata: [DONE]\n\n", frame, finish)
				}
				marker := "RECOVERED"
				switch kind {
				case "kiro":
					srv, k, c := nativeKiroServer(t, up)
					s, key = srv, k
					addKiro(t, s, c, "us-east-1", true)
					model = "kiro/us-east-1/kmodel"
					marker = "KIRO_COMPLETE"
				case "workbuddy":
					s, key, _ = nativeWBServer(t, up)
					addWB(t, s, "cn", time.Now().Add(time.Hour).Unix())
					model = "workbuddy/cn/shared"
				case "qoder":
					s, key, _ = nativeQoderServer(t, up)
					addQoder(t, s, "cn")
					model = "qoder/cn/qmodel"
				}
				s.Store.UpdateSettings(func(c *storage.Settings) { c.MaxRetries = tc.limit; c.Pool.RateCooldownSec = 60 })
				request := func() *httptest.ResponseRecorder {
					return responseRequest(s, key, "/v1/chat/completions", fmt.Sprintf(`{"model":%q,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, model))
				}
				w := request()
				if w.Code != tc.want || calls != min(2, tc.limit) || s.Store.Logs(1)[0].Attempts != calls || (strings.Contains(w.Body.String(), marker) != (tc.want == 200)) {
					t.Fatalf("calls=%d log=%+v HTTP %d %s", calls, s.Store.Logs(1)[0], w.Code, w.Body.String())
				}
				w = request()
				if w.Code != 200 || strings.Count(w.Body.String(), marker) != 1 || calls != min(2, tc.limit)+1 {
					t.Fatalf("next request calls=%d HTTP %d %s", calls, w.Code, w.Body.String())
				}
			})
		}
	}
}

func TestEmptyTurnWithUsageIsCountedOnce(t *testing.T) {
	for _, kind := range []string{"kiro", "workbuddy"} {
		t.Run(kind, func(t *testing.T) {
			var s *Server
			var model, key string
			calls := 0
			up := func(w http.ResponseWriter, r *http.Request) {
				calls++
				if kind == "kiro" {
					w.Write(kiroFrame("metadataEvent", `{"tokenUsage":{"uncachedInputTokens":9,"outputTokens":1}}`))
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "data: "+`{"choices":[{"index":0,"delta":{"role":"assistant"},"finish_reason":"stop"}]}`+"\n\ndata: "+`{"choices":[],"usage":{"prompt_tokens":9,"completion_tokens":1}}`+"\n\ndata: [DONE]\n\n")
			}
			if kind == "kiro" {
				srv, k, c := nativeKiroServer(t, up)
				s, key = srv, k
				addKiro(t, s, c, "us-east-1", true)
				model = "kiro/us-east-1/kmodel"
			} else {
				s, key, _ = nativeWBServer(t, up)
				addWB(t, s, "cn", time.Now().Add(time.Hour).Unix())
				model = "workbuddy/cn/shared"
			}
			s.Store.UpdateSettings(func(st *storage.Settings) { st.MaxRetries = 3 })
			w := responseRequest(s, key, "/v1/chat/completions", fmt.Sprintf(`{"model":%q,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, model))
			row := s.Store.Logs(1)[0]
			if calls != 1 || row.Attempts != 1 || w.Code != 502 || !row.Usage.Known || row.Usage.InputTokens != 9 || row.Usage.OutputTokens != 1 {
				t.Fatalf("calls=%d status=%d log=%+v", calls, w.Code, row)
			}
		})
	}
}
