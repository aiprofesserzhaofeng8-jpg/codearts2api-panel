package awsquick

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"codearts2api/internal/provider"
	"github.com/coder/websocket"
)

func TestImageAndClientToolRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	const tenantPath = "/integration/quick-work/"
	ws := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("missing tenant credential")
			http.Error(w, "auth", 401)
			return
		}
		switch r.URL.Path {
		case tenantPath + "upload-attachment":
			b, _ := io.ReadAll(r.Body)
			if !bytes.Equal(b, picture.Bytes()) || r.URL.Query().Get("contentType") != "image/png" {
				t.Error("wrong image")
			}
			io.WriteString(w, `{"attachmentId":"att1"}`)
		case tenantPath + "attachment-dlp-status":
			io.WriteString(w, `{"dlpJobStatus":"COMPLETED","policyAction":"ALLOW"}`)
		case tenantPath + "qbs-event":
			b, _ := io.ReadAll(r.Body)
			if !bytes.Contains(b, []byte("files/upload/")) || !bytes.Contains(b, []byte("att1")) {
				t.Error("missing conversation binding")
			}
			io.WriteString(w, `{"eventResponse":{"invokeAgentResponse":{"body":"{\"files\":[{\"path\":\"workspace/upload/image.png\"}]}"}}}`)
		default:
			conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
			if err != nil {
				return
			}
			defer conn.CloseNow()
			for {
				_, raw, err := conn.Read(ctx)
				if err != nil {
					return
				}
				var envelope struct{ Payload struct{ Payload []byte } }
				var ev quickEvent
				if json.Unmarshal(raw, &envelope) != nil || json.Unmarshal(envelope.Payload.Payload, &ev) != nil {
					t.Error("bad frame")
					return
				}
				if ev.Type == "session_delete" {
					return
				}
				if ev.Type != "user_message" {
					continue
				}
				var user struct {
					Text        string
					Attachments []struct{ Path string }
				}
				if err := json.Unmarshal(ev.Payload, &user); err != nil {
					t.Error(err)
					return
				}
				if len(user.Attachments) != 1 || user.Attachments[0].Path != "workspace/upload/image.png" {
					t.Error("missing image on turn")
				}
				reply := "confirmed tool result"
				if !strings.Contains(user.Text, "Result for call_") {
					marker := regexp.MustCompile(`quick_calls_[a-f0-9-]+`).FindString(user.Text)
					if marker == "" {
						t.Error("missing tool spec")
					}
					reply = `{"` + marker + `":[{"name":"lookup","arguments":{"item":"color"}}]}`
				} else if !strings.Contains(user.Text, "blue") || !strings.Contains(user.Text, "Previous assistant tool calls:") {
					t.Error("incomplete followup history")
				}
				for _, v := range []object{{"type": "text_delta", "payload": object{"delta": reply[:4]}}, {"type": "text_delta", "payload": object{"delta": reply[4:]}}, {"type": "turn_completed"}} {
					b, _ := json.Marshal(v)
					if err := conn.Write(ctx, websocket.MessageText, b); err != nil {
						return
					}
				}
			}
		}
	}))
	defer ws.Close()
	origin, _ := url.Parse(ws.URL)
	c := New()
	c.HTTP.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		r = r.Clone(r.Context())
		r.URL.Scheme = origin.Scheme
		r.URL.Host = origin.Host
		r.Host = origin.Host
		return http.DefaultTransport.RoundTrip(r)
	})
	raw, _ := json.Marshal(credential{Access: "fixture", RefreshToken: "refresh", ClientID: "client", Secret: "secret", Actor: "arn:test", Tenant: testTenant, Region: "us-east-1", Expires: time.Now().Unix() + 3600})
	for _, mode := range chatModes {
		if mode.id == "smart" {
			body := []byte(`{"messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"lookup"}}]}`)
			err := c.Stream(ctx, raw, provider.Request{Model: mode.id, Body: body}, func([]byte) error { return nil })
			if err == nil || !strings.Contains(err.Error(), "Smart") || mode.toolCalling != "unsupported" {
				t.Fatal("Smart tool restriction", err)
			}
			continue
		}
		history := []object{{"role": "user", "content": []object{{"type": "image_url", "image_url": object{"url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(picture.Bytes())}}}}}
		run := func() []map[string]any {
			b, _ := json.Marshal(object{"tools": []object{{"type": "function", "function": object{"name": "lookup", "parameters": object{"type": "object"}}}}, "messages": history})
			var choices []map[string]any
			err := c.Stream(ctx, raw, provider.Request{Model: mode.id, Body: b}, func(b []byte) error {
				var v struct{ Choices []map[string]any }
				if err := json.Unmarshal(b, &v); err != nil {
					return err
				}
				choices = append(choices, v.Choices...)
				return nil
			})
			if err != nil || len(choices) != 2 {
				t.Fatalf("%s %v %v", mode.id, err, choices)
			}
			return choices
		}
		first := run()
		if first[1]["finish_reason"] != "tool_calls" {
			t.Fatal(first)
		}
		calls := first[0]["delta"].(map[string]any)["tool_calls"].([]any)
		call := calls[0].(map[string]any)
		history = append(history, object{"role": "assistant", "tool_calls": calls}, object{"role": "tool", "tool_call_id": call["id"], "content": "blue"})
		last := run()
		if last[1]["finish_reason"] != "stop" || last[0]["delta"].(map[string]any)["content"] != "confirmed tool result" {
			t.Fatal(last)
		}
	}
}

func TestAttachmentRequiresDLPClearance(t *testing.T) {
	for _, verdict := range []string{"BLOCK", "WARN", ""} {
		c := New()
		c.HTTP.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
			resp := `{"attachmentId":"a","path":"/already-uploaded"}`
			if r.Method == "GET" {
				resp = `{"dlpJobStatus":"COMPLETED","policyAction":"` + verdict + `"}`
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(resp))}, nil
		})
		_, err := c.uploadImage(context.Background(), testTenant, "fixture", "thread", imageFile{"test.png", "image/png", []byte("fixture")})
		if err == nil {
			t.Fatalf("accepted verdict %q", verdict)
		}
	}
}

func TestBridgeRejectsUnrequestedCalls(t *testing.T) {
	b := toolBridge{marker: "test_marker", allowed: map[string]bool{"lookup": true}, single: true, required: "lookup"}
	for _, reply := range []string{`{"test_marker":[{"name":"other","arguments":{}}]}`, `{"test_marker":[{"name":"lookup","arguments":42}]}`, `a normal answer`, `{"test_marker":[{"name":"lookup","arguments":{}},{"name":"lookup","arguments":{}}]}`} {
		if _, err := b.reply(reply); err == nil {
			t.Error("invalid reply", reply)
		}
	}
}
