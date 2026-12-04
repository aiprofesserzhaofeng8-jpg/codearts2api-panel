package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"codearts2api/internal/provider"
	"codearts2api/internal/trae"
)

// The catalog and generation endpoints are fixtures. The client, group routing,
// model sync and both wire adapters are the same ones used in production.
func TestPiNewModelClientFunctions(t *testing.T) {
	if os.Getenv("CODEARTS_U6_PI") != "1" {
		t.Skip("opt-in Pi acceptance")
	}
	for _, platform := range []string{provider.Kiro, provider.Trae} {
		t.Run(platform, func(t *testing.T) {
			work := t.TempDir()
			var b [16]byte
			rand.Read(b[:])
			marker := hex.EncodeToString(b[:])
			if err := os.WriteFile(filepath.Join(work, "probe.txt"), []byte(marker), 0600); err != nil {
				t.Fatal(err)
			}
			const model = "new-tool-fixture-1"
			var calls atomic.Int32
			mock := func(w http.ResponseWriter, r *http.Request) {
				switch {
				case strings.Contains(r.Header.Get("X-Amz-Target"), "ListAvailableModels"):
					fmt.Fprintf(w, `{"models":[{"modelId":%q,"tokenLimits":{"maxInputTokens":131072,"maxOutputTokens":8192}}]}`, model)
					return
				case r.URL.Path == trae.ModelsPath:
					fmt.Fprintf(w, `{"config_info_list":[{"config_name":%q}]}`, model)
					return
				}
				if r.URL.Path != trae.ChatPath && !strings.Contains(r.Header.Get("X-Amz-Target"), "GenerateAssistantResponse") {
					http.NotFound(w, r)
					return
				}
				raw, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					return
				}
				count := calls.Add(1)
				if !bytes.Contains(raw, []byte(model)) || !bytes.Contains(raw, []byte(`"name":"read"`)) {
					t.Errorf("missing model or read declaration on turn %d", count)
				}
				if count > 2 || (count == 2) != bytes.Contains(raw, []byte(marker)) {
					t.Errorf("unexpected marker on turn %d", count)
					http.Error(w, "unexpected turn", 400)
					return
				}
				if platform == provider.Kiro {
					w.Header().Set("Content-Type", "application/vnd.amazon.eventstream")
					if count == 1 {
						for _, v := range []string{`{"toolUseId":"call_pi","name":"read"}`, `{"toolUseId":"call_pi","input":"{\"path\":\"probe.txt\"}"}`, `{"toolUseId":"call_pi","stop":true}`} {
							w.Write(kiroFrame("toolUseEvent", v))
						}
					} else {
						if !bytes.Contains(raw, []byte(`"toolResults"`)) {
							t.Error("missing native Kiro tool result")
						}
						w.Write(kiroFrame("assistantResponseEvent", fmt.Sprintf(`{"content":%q}`, marker)))
					}
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if count == 1 {
					io.WriteString(w, "event: output\ndata: "+`{"tool_calls":[{"index":0,"id":"call_pi","function_call":{"name":"read","arguments":"{\"path\":\"probe.txt\"}"}}]}`+"\n\nevent: done\ndata: {\"finish_reason\":\"tool_calls\"}\n\n")
				} else {
					if !bytes.Contains(raw, []byte(`"role":"tool"`)) {
						t.Error("missing native Trae tool result")
					}
					fmt.Fprintf(w, "event: output\ndata: {\"response\":%q}\n\nevent: done\ndata: {\"finish_reason\":\"stop\"}\n\n", marker)
				}
			}
			var s *Server
			var key string
			if platform == provider.Kiro {
				srv, k, c := nativeKiroServer(t, mock)
				s, key = srv, k
				addKiro(t, s, c, "us-east-1", true)
			} else {
				s, key, _ = nativeTraeServer(t, mock)
				addTrae(t, s)
			}
			if err := s.RefreshModels(context.Background()); err != nil {
				t.Fatal(err)
			}
			public := ""
			for _, m := range s.Store.UnifiedSnapshot().Models {
				for _, src := range m.Sources {
					if strings.HasSuffix(src.ID, "/"+model) {
						public = m.Name
					}
				}
			}
			if public == "" {
				t.Fatalf("no unified name after catalog refresh: %+v", s.Store.UnifiedSnapshot().Models)
			}
			grantFixtureAccounts(t, s.Store)
			gateway := httptest.NewServer(s.Handler())
			defer gateway.Close()
			agent := filepath.Join(work, "agent")
			if err := os.Mkdir(agent, 0700); err != nil {
				t.Fatal(err)
			}
			profile := map[string]any{"providers": map[string]any{"fixture": map[string]any{"baseUrl": gateway.URL + "/v1", "api": "openai-completions", "apiKey": "${FIXTURE_PANEL_KEY}", "authHeader": true, "models": []any{map[string]any{"id": public, "name": public, "contextWindow": 131072, "maxTokens": 8192}}}}}
			if err := os.WriteFile(filepath.Join(agent, "models.json"), mustJSON(profile), 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "pi", "--agent-dir", agent, "--offline", "--no-session", "--no-extensions", "--no-mcp", "--no-skills", "--no-context-files", "--no-prompt-templates", "--provider", "fixture", "--model", public, "--tools", "read", "--mode", "json", "--print", "Read only probe.txt and reply with its exact contents.")
			cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + work, "FIXTURE_PANEL_KEY=" + key, "PI_TELEMETRY=0"}
			cmd.Dir = work
			out, err := cmd.CombinedOutput()
			var executed, answered bool
			for _, line := range bytes.Split(out, []byte{'\n'}) {
				var e struct {
					Type     string
					IsError  bool
					ToolName string
					Message  struct {
						Role    string
						Content []struct{ Text string }
					}
				}
				if json.Unmarshal(line, &e) != nil {
					continue
				}
				if e.Type == "tool_execution_end" && e.ToolName == "read" && !e.IsError {
					executed = true
				}
				if e.Type == "message_end" && e.Message.Role == "assistant" {
					for _, c := range e.Message.Content {
						if c.Text == marker {
							answered = true
						}
					}
				}
			}
			if err != nil || !executed || !answered || calls.Load() != 2 {
				t.Fatalf("Pi err=%v calls=%d read=%t answered=%t output=%s", err, calls.Load(), executed, answered, strings.ReplaceAll(string(out), key, "[redacted]"))
			}
		})
	}
}

// An upstream catalog entry without modalities must let the client send image
// bytes and the upstream decide whether the newly discovered model accepts them.
func TestDiscoveredKiroImagePassthrough(t *testing.T) {
	const id = "future-model-without-modalities"
	const pixels = "AQIDBAUG"
	var calls atomic.Int32
	s, key, client := nativeKiroServer(t, func(w http.ResponseWriter, r *http.Request) {
		target := r.Header.Get("X-Amz-Target")
		switch {
		case strings.Contains(target, "ListAvailableModels"):
			fmt.Fprintf(w, `{"models":[{"modelId":%q,"tokenLimits":{"maxInputTokens":131072,"maxOutputTokens":8192}}]}`, id)
		case strings.Contains(target, "GenerateAssistantResponse"):
			calls.Add(1)
			body, err := io.ReadAll(r.Body)
			if err != nil || !bytes.Contains(body, []byte(`"bytes":"`+pixels+`"`)) || !bytes.Contains(body, []byte(id)) {
				t.Error("model identity or image bytes did not reach the adapter")
			}
			w.Header().Set("Content-Type", "application/vnd.amazon.eventstream")
			w.Write(kiroFrame("assistantResponseEvent", `{"content":"received-image"}`))
		default:
			http.NotFound(w, r)
		}
	})
	addKiro(t, s, client, "us-east-1", true)
	if err := s.RefreshModels(context.Background()); err != nil {
		t.Fatal(err)
	}
	grantFixtureAccounts(t, s.Store)
	public := ""
	for _, model := range s.Store.UnifiedSnapshot().Models {
		for _, source := range model.Sources {
			if source.ID == "kiro/us-east-1/"+id {
				public = model.Name
			}
		}
	}
	if public == "" {
		t.Fatal("refresh did not discover model")
	}
	var list struct{ Data []map[string]any }
	if err := json.Unmarshal(scopedModelRequest(s, key).Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	listed := false
	for _, row := range list.Data {
		if row["id"] == public {
			listed = true
			if row["image_passthrough"] != true || row["supports_images"] != nil || fmt.Sprint(row["input_modalities"]) != "[text image]" {
				t.Fatal(row)
			}
		}
	}
	if !listed {
		t.Fatal("missing authorized model")
	}
	request := fmt.Sprintf(`{"model":%q,"stream":true,"messages":[{"role":"user","content":[{"type":"text","text":"inspect"},{"type":"image_url","image_url":{"url":"data:image/png;base64,%s"}}]}]}`, public, pixels)
	w := responseRequest(s, key, "/v1/chat/completions", request)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "received-image") || calls.Load() != 1 {
		t.Fatalf("calls=%d status=%d body=%s", calls.Load(), w.Code, w.Body.String())
	}
}
