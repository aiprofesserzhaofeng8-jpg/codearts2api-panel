package server

import (
	"codearts2api/internal/codearts"
	"codearts2api/internal/storage"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestGatewayStreamTiming(t *testing.T) {
	for _, path := range []string{"/v1/chat/completions", "/v1/messages", "/v1/responses"} {
		for _, mode := range []string{"idle", "heartbeat", "before"} {
			t.Run(path+"/"+mode, func(t *testing.T) {
				t.Parallel()
				var calls atomic.Int32
				s, key, model, _ := interruptionServer(t, "codearts", func(w http.ResponseWriter, r *http.Request) {
					_, _ = io.Copy(io.Discard, r.Body)
					calls.Add(1)
					if mode == "before" {
						<-r.Context().Done()
						return
					}
					fmt.Fprint(w, interruptionPayload("codearts", "X", false))
					w.(http.Flusher).Flush()
					if mode == "idle" {
						<-r.Context().Done()
						return
					}
					time.Sleep(2500 * time.Millisecond)
					fmt.Fprint(w, interruptionPayload("codearts", "Y", true))
				})
				s.Store.UpdateSettings(func(c *storage.Settings) {
					c.MaxRetries = 1
					c.RequestTimeout = 5
					c.StreamIdleTimeout = 1
					c.StreamKeepalive = 1
					if mode == "heartbeat" {
						c.StreamIdleTimeout = 4
					}
				})
				w := httptest.NewRecorder()
				req := httptest.NewRequest("POST", path, strings.NewReader(fmt.Sprintf(`{"model":%q,"stream":true,"max_tokens":32,"messages":[{"role":"user","content":"hello"}],"input":"hello"}`, model)))
				req.Header.Set("Authorization", "Bearer "+key)
				s.Handler().ServeHTTP(w, req)
				log := s.Store.Logs(1)[0]
				body := w.Body.String()
				if calls.Load() != 1 || log.Attempts != 1 {
					t.Fatalf("calls=%d attempts=%d", calls.Load(), log.Attempts)
				}
				switch mode {
				case "idle":
					if w.Code != 200 || log.Status != 504 || !strings.Contains(body, "上游 1 秒无数据") || !strings.Contains(body, map[string]string{"/v1/messages": "event: error", "/v1/responses": "event: response.failed", "/v1/chat/completions": "\"error\""}[path]) {
						t.Fatal(w.Code, body)
					}
				case "before":
					if w.Code != 504 || strings.Contains(body, ": keepalive") || !strings.Contains(body, "上游 1 秒无数据") {
						t.Fatal(w.Code, body)
					}
				case "heartbeat":
					if w.Code != 200 || strings.Count(body, ": keepalive\n\n") < 2 || strings.Index(body, "X") > strings.Index(body, ": keepalive") || log.OutputLen != 2 || !log.Usage.Known || log.Usage.OutputTokens != 1 || log.FirstTokenMS == nil || *log.FirstTokenMS >= 2000 {
						t.Fatal(body, log)
					}
				}
			})
		}
	}
}

func TestActiveAndBlockingTimeouts(t *testing.T) {
	for _, mode := range []string{"active", "total", "unlimited", "blocking", "failover"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			var calls atomic.Int32
			s, key, model, first := interruptionServer(t, "codearts", func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				call := calls.Add(1)
				if mode == "failover" && call == 1 {
					<-r.Context().Done()
					return
				}
				if mode == "blocking" {
					time.Sleep(1300 * time.Millisecond)
				} else if mode != "failover" {
					for i := 0; i < 12; i++ {
						select {
						case <-r.Context().Done():
							return
						case <-time.After(100 * time.Millisecond):
						}
						fmt.Fprint(w, `data: {"choices":[{"delta":{"reasoning_content":"think"}}]}`+"\n\n")
						w.(http.Flusher).Flush()
					}
				}
				io.WriteString(w, interruptionPayload("codearts", "complete", true))
			})
			if mode == "failover" {
				a := *s.Store.Account(first)
				a.ID = "second"
				a.Name = "second"
				sess := *codearts.StoredSession(&a)
				sess.AccessKey = "fixture-second"
				a.NativeCredential = &sess
				s.Store.UpsertAccount(&a)
				grantFixtureAccounts(t, s.Store)
			}
			s.Store.UpdateSettings(func(c *storage.Settings) {
				c.RequestTimeout = 5
				c.StreamIdleTimeout = 1
				c.StreamKeepalive = 0
				c.MaxRetries = 2
				if mode == "total" || mode == "unlimited" {
					c.RequestTimeout = 1
				}
				c.RequestTimeoutUnlimited = mode == "unlimited"
			})
			w := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(fmt.Sprintf(`{"model":%q,"stream":%t,"messages":[{"role":"user","content":"hello"}]}`, model, mode != "blocking")))
			req.Header.Set("Authorization", "Bearer "+key)
			s.Handler().ServeHTTP(w, req)
			log := s.Store.Logs(1)[0]
			body := w.Body.String()
			if mode == "total" {
				if log.Status != 504 || !strings.Contains(body, "请求超过网关总时限 1 秒") || strings.Contains(body, "context deadline exceeded") {
					t.Fatal(w.Code, body)
				}
			} else if log.Status != 200 || !strings.Contains(body, "complete") {
				t.Fatal(w.Code, body)
			}
			want := 1
			if mode == "failover" {
				want = 2
				if len(log.AttemptDetails) != 2 || log.AttemptDetails[0].Account == log.AttemptDetails[1].Account {
					t.Fatal(log.AttemptDetails)
				}
			}
			if calls.Load() != int32(want) || log.Attempts != want {
				t.Fatal(calls.Load(), log)
			}
		})
	}
}

type timedStream func(context.Context, func([]byte) error) error

func (f timedStream) Stream(ctx context.Context, _ string, _ []byte, emit func([]byte) error) error {
	return f(ctx, emit)
}

func TestStreamingActivityRenewsIdleDeadline(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	calls, frames := 0, 0
	tr := idleTransport{interval: 300 * time.Millisecond, transport: timedStream(func(ctx context.Context, emit func([]byte) error) error {
		calls++
		for i := 0; i < 12; i++ {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
			if err := emit([]byte(`{"choices":[{"delta":{"reasoning_content":"thinking"}}]}`)); err != nil {
				return err
			}
		}
		return nil
	})}
	err := tr.Stream(ctx, "model", nil, func([]byte) error { frames++; return nil })
	if err != nil || calls != 1 || frames != 12 {
		t.Fatal(err, calls, frames)
	}
}

func TestAdminTimeoutRanges(t *testing.T) {
	s := poolServer(t, 1)
	for _, body := range []string{`{"request_timeout_sec":29}`, `{"request_timeout_sec":86401}`, `{"stream_idle_timeout_sec":29}`, `{"stream_idle_timeout_sec":3601}`, `{"stream_keepalive_sec":4}`, `{"stream_keepalive_sec":121}`} {
		w := httptest.NewRecorder()
		s.handleAdminSettings(w, httptest.NewRequest("POST", "/admin/api/settings", strings.NewReader(body)))
		if w.Code != 400 {
			t.Fatal(body, w.Code)
		}
	}
	postSettings(t, s, `{"request_timeout_sec":86400,"request_timeout_unlimited":true,"stream_idle_timeout_sec":30,"stream_keepalive_sec":0}`)
	got := s.Store.Settings()
	if got.TotalTimeout() != 0 || got.RequestTimeout != 86400 || got.StreamIdleTimeout != 30 || got.StreamKeepalive != 0 {
		t.Fatal("incorrect settings after save")
	}
}
