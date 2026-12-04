package chatgpt

import (
	"codearts2api/internal/provider"
	"codearts2api/internal/providerhttp"
	"context"
	"encoding/json"
	"io"
	"net/http"
)

func (*Client) ResolveProtocol(_ json.RawMessage, _ provider.Model, _ provider.Protocol) (provider.Protocol, error) {
	return provider.ResponsesProtocol, nil
}
func (c *Client) StreamNative(ctx context.Context, raw json.RawMessage, r provider.Request, emit func([]byte) error) error {
	a, err := decode(raw)
	if err != nil {
		return err
	}
	if r.Protocol != provider.ResponsesProtocol || !providerhttp.ModelID(r.Model) {
		return providerhttp.Invalid("ChatGPT", "协议或型号无效")
	}
	body, err := providerhttp.NativeBody(r, a.AuthMode == "codex")
	if err != nil {
		return err
	}
	endpoint := c.API + "/responses"
	if a.AuthMode == "codex" {
		endpoint = c.Backend + "/responses"
	}
	h := headers(a)
	h.Set("Accept", "text/event-stream")
	if r.SessionID != "" {
		h.Set("Session_id", r.SessionID)
	}
	resp, err := providerhttp.Do(ctx, c.HTTP, "ChatGPT", http.MethodPost, endpoint, h, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return readReply(ctx, resp, func(body io.Reader) error { return providerhttp.NativeSSE(ctx, body, r.Protocol, "ChatGPT", emit) })
}
