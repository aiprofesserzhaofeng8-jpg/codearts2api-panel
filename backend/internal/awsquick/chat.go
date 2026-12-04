package awsquick

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"codearts2api/internal/egress"
	"codearts2api/internal/provider"
	"codearts2api/internal/providerhttp"
	"github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream"
	"github.com/coder/websocket"
)

type object = map[string]any

func uuid() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

type quickEvent struct {
	Type    string
	Payload json.RawMessage
}

func packet(kind string, data any) ([]byte, error) {
	inner, e := json.Marshal(object{"type": kind, "payload": data})
	if e != nil {
		return nil, e
	}
	return json.Marshal(object{"eventType": "rawInputEvent", "payload": object{"payload": inner}})
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func supportsMode(id string) bool {
	for _, mode := range chatModes {
		if mode.id == id {
			return true
		}
	}
	return false
}

func (c *Client) Stream(ctx context.Context, raw json.RawMessage, r provider.Request, emit func([]byte) error) error {
	a, e := decode(raw)
	if e != nil {
		return e
	}
	if !supportsMode(r.Model) {
		return invalid("Quick 模式未启用")
	}
	input, e := parseInput(r.Body)
	if e != nil {
		return e
	}
	if r.Model == "smart" && input.bridge.marker != "" {
		return invalid("Quick Smart 不接受客户端函数调用，请使用 Balanced 或 Fast")
	}
	if strings.TrimSpace(input.text) == "" {
		return invalid("Quick 需要文本输入")
	}
	thread, msg, outpost := uuid(), uuid(), uuid()
	const surface = "QUICK_WORK_DESKTOP_WINDOWS"
	jwt := a.IDToken
	if jwt == "" {
		jwt = a.Access
	}
	q := url.Values{"surfaceType": {surface}, "outpostId": {outpost}, "token": {jwt}}
	user := object{"text": input.text, "thread_id": thread, "message_id": msg, "traceId": uuid(), "agent_mode": r.Model, "outpostId": outpost, "surfaceType": surface, "appVersion": appVersion, "send_origin": "programmatic", "had_physical_input": false, "auto_routing": false, "web_search_enabled": false, "pre_approved_tools": []string{}}
	if input.effort != "" {
		user["thinking_effort"] = input.effort
	}
	endpoint := "wss://" + strings.TrimPrefix(strings.TrimRight(a.Tenant, "/"), "https://") + "/streaming/quickwork-chat-bidirectional-stream?" + q.Encode()
	headers := http.Header{"Authorization": {"Bearer " + jwt}, "Origin": {"file://"}, "X-Surface-Type": {surface}, "X-Outpost-Id": {outpost}, "X-Agent-Service-Type": {"UNIFIED_QUICK"}}
	httpClient := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) { return egress.Do(c.HTTP, r) }), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	conn, resp, e := websocket.Dial(ctx, endpoint, &websocket.DialOptions{HTTPClient: httpClient, HTTPHeader: headers})
	if e != nil {
		if resp != nil && resp.StatusCode >= 400 {
			return providerhttp.FailureResponse(name, resp)
		}
		return provider.NewTransportError(name, e)
	}
	defer conn.CloseNow()
	conn.SetReadLimit(8 << 20)
	send := func(ctx context.Context, kind string, data any) error {
		buf, e := packet(kind, data)
		if e != nil {
			return e
		}
		if e = conn.Write(ctx, websocket.MessageBinary, buf); e != nil {
			return provider.NewTransportError(name, e)
		}
		return nil
	}
	if e = send(ctx, "session_connect", object{"actor_id": a.Actor, "surfaceType": surface, "outpostId": outpost, "appVersion": appVersion}); e != nil {
		return e
	}
	if e = send(ctx, "federate_status", object{}); e != nil {
		return e
	}
	if e = send(ctx, "session_create", object{"session_id": thread, "title": "API chat"}); e != nil {
		return e
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		_ = send(cleanup, "session_delete", object{"session_id": thread})
	}()
	if len(input.images) > 0 {
		attachments := make([]object, 0, len(input.images))
		for _, img := range input.images {
			metadata, err := c.uploadImage(ctx, a.Tenant, jwt, thread, img)
			if err != nil {
				return err
			}
			attachments = append(attachments, metadata)
		}
		user["attachments"] = attachments
	}
	check, _ := json.Marshal(object{"type": "user_message", "payload": user})
	if len(check) > 63*1024 {
		return &provider.Error{Status: 413, Message: "Quick 文本超过单次输入上限"}
	}
	if e = send(ctx, "user_message", user); e != nil {
		return e
	}
	return readReply(ctx, conn, r.Model, msg, input.bridge, emit)
}
func unpack(kind websocket.MessageType, b []byte) ([]quickEvent, error) {
	var out []quickEvent
	add := func(raw []byte) error {
		var v quickEvent
		if json.Unmarshal(raw, &v) != nil || v.Type == "" {
			return providerhttp.Broken(name)
		}
		out = append(out, v)
		return nil
	}
	if kind == websocket.MessageText || json.Valid(b) {
		err := add(b)
		return out, err
	}
	reader := bytes.NewReader(b)
	dec := eventstream.NewDecoder()
	for reader.Len() > 0 {
		m, e := dec.Decode(reader, nil)
		if e != nil {
			return nil, providerhttp.Broken(name)
		}
		if v := m.Headers.Get(":message-type"); v != nil && v.String() != "event" {
			return nil, providerhttp.Broken(name)
		}
		var wrapper struct{ Payload []byte }
		if json.Unmarshal(m.Payload, &wrapper) != nil {
			return nil, providerhttp.Broken(name)
		}
		if e = add(wrapper.Payload); e != nil {
			return nil, e
		}
	}
	return out, nil
}
func readReply(ctx context.Context, conn *websocket.Conn, model, id string, bridge toolBridge, emit func([]byte) error) error {
	seen := false
	var buffered strings.Builder
	var usage map[string]int
	var resolvedModel string
	var drainUntil time.Time
	chunk := func(delta object, finish any) error {
		v := object{"id": "chatcmpl-" + id, "object": "chat.completion.chunk", "model": model, "choices": []any{object{"index": 0, "delta": delta, "finish_reason": finish}}}
		if finish != nil && resolvedModel != "" {
			v["resolved_model_id"] = resolvedModel
		}
		if finish != nil && usage != nil {
			v["usage"] = usage
		}
		b, e := json.Marshal(v)
		if e != nil {
			return e
		}
		return emit(b)
	}
	finish := func() error {
		if !seen {
			return providerhttp.Broken(name)
		}
		if bridge.marker != "" {
			calls, err := bridge.reply(buffered.String())
			if err != nil {
				return err
			}
			delta := object{"role": "assistant"}
			finishReason := "stop"
			if len(calls) > 0 {
				delta["tool_calls"] = calls
				finishReason = "tool_calls"
			} else {
				delta["content"] = buffered.String()
			}
			if err := chunk(delta, nil); err != nil {
				return err
			}
			return chunk(object{}, finishReason)
		}
		return chunk(object{}, "stop")
	}
	for {
		readCtx := ctx
		cancel := func() {}
		if !drainUntil.IsZero() {
			readCtx, cancel = context.WithDeadline(ctx, drainUntil)
		}
		kind, b, e := conn.Read(readCtx)
		cancel()
		if e != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if !drainUntil.IsZero() && (errors.Is(e, context.DeadlineExceeded) || websocket.CloseStatus(e) == websocket.StatusNormalClosure) {
				return finish()
			}
			return provider.NewTransportError(name, e)
		}
		events, e := unpack(kind, b)
		if e != nil {
			return e
		}
		for _, ev := range events {
			switch ev.Type {
			case "text_delta", "text_complete":
				if ev.Type == "text_delta" {
					drainUntil = time.Time{}
				}
				if ev.Type == "text_complete" && seen {
					continue
				}
				var s string
				if json.Unmarshal(ev.Payload, &s) != nil {
					var p struct{ Text, Delta string }
					if json.Unmarshal(ev.Payload, &p) != nil {
						return providerhttp.Broken(name)
					}
					s = p.Delta
					if s == "" {
						s = p.Text
					}
				}
				if s != "" {
					if bridge.marker != "" {
						if buffered.Len()+len(s) > 8<<20 {
							return providerhttp.Broken(name)
						}
						buffered.WriteString(s)
						seen = true
						continue
					}
					d := object{"content": s}
					if !seen {
						d["role"] = "assistant"
					}
					if e := chunk(d, nil); e != nil {
						return e
					}
					seen = true
				}
			case "turn_usage":
				var u struct {
					Model string `json:"resolved_model_id"`
					In    *int   `json:"input_tokens"`
					Out   *int   `json:"output_tokens"`
				}
				if json.Unmarshal(ev.Payload, &u) != nil {
					continue
				}
				if u.Model != "" {
					resolvedModel = u.Model
				}
				if u.In != nil && u.Out != nil && *u.In >= 0 && *u.Out >= 0 {
					if usage == nil {
						usage = map[string]int{}
					}
					usage["prompt_tokens"] += *u.In
					usage["completion_tokens"] += *u.Out
					usage["total_tokens"] += *u.In + *u.Out
				}
			case "message_start", "tool_start":
				drainUntil = time.Time{}
			case "message_complete":
				var p struct {
					More bool `json:"continuation_expected"`
				}
				if json.Unmarshal(ev.Payload, &p) != nil {
					return providerhttp.Broken(name)
				}
				if p.More {
					drainUntil = time.Time{}
				} else if drainUntil.IsZero() {
					drainUntil = time.Now().Add(3 * time.Second)
				}
			case "turn_completed", "turn_ended", "chat_complete", "stream_ended":
				return finish()
			case "error", "session_error", "turn_failed", "stream_error", "turn_aborted":
				var p struct {
					Status int `json:"status_code"`
				}
				_ = json.Unmarshal(ev.Payload, &p)
				return providerhttp.Failure(name, p.Status)
			}
		}
	}
}
