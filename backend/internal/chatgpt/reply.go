package chatgpt

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"codearts2api/internal/provider"
	"codearts2api/internal/providerhttp"
)

// readReply keeps normal SSE incremental. Some endpoints send SSE with a
// generic media type; inspect just the framing before passing it to the same decoder.
func readReply(ctx context.Context, resp *http.Response, decode func(io.Reader) error) error {
	if resp.StatusCode != http.StatusOK {
		return providerhttp.FailureResponse("ChatGPT", resp)
	}
	received := time.Now()
	media, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	var err error
	if media == "text/event-stream" {
		err = decode(resp.Body)
	} else {
		err = readOtherReply(ctx, media, bufio.NewReader(resp.Body), decode)
	}
	return providerhttp.ResponsesRetryHint(err, resp.Header, received)
}

func readOtherReply(ctx context.Context, media string, r *bufio.Reader, decode func(io.Reader) error) error {
	// Limit scanning of whitespace ahead of the first SSE field or JSON object.
	for i := 0; i < 512; i++ {
		b, err := r.Peek(1)
		if err != nil {
			if err == io.EOF {
				return replyFormatError("空响应", media)
			}
			return provider.NewTransportError("ChatGPT", err)
		}
		if !bytes.ContainsRune([]byte(" \t\r\n"), rune(b[0])) {
			break
		}
		_, _ = r.Discard(1)
	}
	first, _ := r.Peek(1)
	if len(first) == 0 {
		return replyFormatError("空响应", media)
	}
	switch first[0] {
	case 'd', 'e', ':', 'i', 'r':
		head, _ := r.Peek(6)
		for _, prefix := range []string{"data:", "event:", ":", "id:", "retry:"} {
			if bytes.HasPrefix(head, []byte(prefix)) {
				return decode(r)
			}
		}
	case '{':
		const maxJSON = 8 << 20
		b, err := io.ReadAll(io.LimitReader(r, maxJSON+1))
		if err != nil {
			return provider.NewTransportError("ChatGPT", err)
		}
		var obj map[string]json.RawMessage
		if len(b) > maxJSON || json.Unmarshal(b, &obj) != nil {
			return replyFormatError("无效或过大的 JSON", media)
		}
		if e := providerhttp.ResponsesFailure("ChatGPT", providerhttp.Field(obj, "type"), obj); e != nil {
			return e
		}
		if raw := obj["error"]; len(raw) > 0 && string(raw) != "null" {
			return providerhttp.ResponsesFailure("ChatGPT", "error", obj)
		}
		if providerhttp.Field(obj, "object") == "response" {
			status := providerhttp.Field(obj, "status")
			if status == "failed" || status == "cancelled" {
				return providerhttp.ResponsesFailure("ChatGPT", "response."+status, map[string]json.RawMessage{"response": b})
			}
			if (status == "completed" || status == "incomplete") && providerhttp.Field(obj, "id") != "" && len(bytes.TrimSpace(obj["output"])) > 0 && bytes.TrimSpace(obj["output"])[0] == '[' {
				// Reuse the existing converters and validation, including exact tool arguments.
				created, _ := json.Marshal(map[string]any{"type": "response.created", "sequence_number": 0, "response": map[string]any{"id": obj["id"], "model": obj["model"], "created_at": obj["created_at"], "object": "response", "status": "in_progress", "output": []any{}}})
				end, _ := json.Marshal(map[string]any{"type": "response." + status, "sequence_number": 1, "response": json.RawMessage(b)})
				return decode(io.MultiReader(strings.NewReader("data: "), bytes.NewReader(created), strings.NewReader("\n\ndata: "), bytes.NewReader(end), strings.NewReader("\n\n")))
			}
		}
		return replyFormatError("未识别的 JSON 对象", media)
	case '<':
		head, _ := r.Peek(256)
		lower := strings.ToLower(string(bytes.TrimSpace(head)))
		if strings.HasPrefix(lower, "<!doctype html") || strings.HasPrefix(lower, "<html") || media == "text/html" {
			return replyFormatError("HTML 页面", media)
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return replyFormatError("未识别的响应正文", media)
}

func replyFormatError(kind, media string) error {
	switch media {
	case "text/html", "text/plain", "application/json", "application/octet-stream":
	case "":
		media = "未声明"
	default:
		media = "其他"
	}
	return &provider.Error{Status: 502, Message: "ChatGPT 返回" + kind + "（HTTP 200，Content-Type " + media + "）"}
}
