package server

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestChatGPTReplyClassification(t *testing.T) {
	for _, path := range []string{"/v1/chat/completions", "/v1/responses"} {
		for _, tc := range []struct {
			name, media, body, want string
			status                  int
		}{
			{"unlabelled_sse", "text/plain", "", "NATIVE_COMPLETE", 200},
			{"json", "application/json", `{"id":"r1","object":"response","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"JSON_OK"}]}]}`, "JSON_OK", 200},
			{"json_error", "application/json", `{"error":{"code":"context_length_exceeded","message":"private marker"}}`, "上下文超限", 400},
			{"html", "text/html", "<!doctype html><title>private marker</title>", "HTML 页面", 502},
		} {
			t.Run(path+"/"+tc.name, func(t *testing.T) {
				s, key := responsesFailureServer(t, false, func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", tc.media)
					w.WriteHeader(200)
					if tc.body == "" {
						subscriptionComplete(w, "chatgpt", false)
					} else {
						io.WriteString(w, tc.body)
					}
				})
				res := responseRequest(s, key, path, mappedBody(path, true, failurePublic))
				if res.Code != tc.status || !strings.Contains(res.Body.String(), tc.want) || strings.Contains(res.Body.String(), "private marker") {
					t.Fatalf("HTTP %d: %s", res.Code, res.Body.String())
				}
			})
		}
	}
}
