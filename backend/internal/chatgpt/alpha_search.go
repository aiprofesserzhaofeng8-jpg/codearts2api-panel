// SPDX-License-Identifier: LGPL-3.0-only
// Native alpha-search endpoint and minimal-header/sanitization rules adapted from
// Wei-Shaw/sub2api openai_alpha_search.go, ba81c7fd758e425d67f856d601147ef0c5263d3f.
// See ../responsescompat/UPSTREAM.md and its LICENSE/COPYING.
package chatgpt

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"codearts2api/internal/provider"
	"codearts2api/internal/providerhttp"
)

type alphaEndpointError struct{ error }

func (e *alphaEndpointError) Unwrap() error           { return e.error }
func (*alphaEndpointError) NonRetryableRequest() bool { return true }

// AlphaSearch keeps native commands, results and opaque continuation data intact.
func (c *Client) AlphaSearch(ctx context.Context, raw json.RawMessage, r provider.AlphaSearchRequest) (json.RawMessage, error) {
	a, err := decode(raw)
	if err != nil {
		return nil, err
	}
	var body map[string]json.RawMessage
	if json.Unmarshal(r.Body, &body) != nil || body == nil || !providerhttp.ModelID(r.Model) {
		return nil, providerhttp.Invalid("ChatGPT", "搜索请求无效")
	}
	body["model"], _ = json.Marshal(r.Model)
	for _, k := range []string{"prompt_cache_key", "prompt_cache_retention", "store"} {
		delete(body, k)
	}
	endpoint := c.API + "/alpha/search"
	if a.AuthMode == "codex" {
		endpoint = c.Backend + "/alpha/search"
	}
	h := headers(a)
	h.Del("OpenAI-Beta")
	h.Set("Accept", "application/json")
	if !providerhttp.Safe(r.ClientVersion, r.Originator, r.UserAgent, r.TurnMetadata) {
		return nil, providerhttp.Invalid("ChatGPT", "搜索客户端标识无效")
	}
	if a.AuthMode == "codex" {
		version, origin, ua := r.ClientVersion, r.Originator, r.UserAgent
		if version == "" {
			version = codexCatalogVersion
		}
		if origin == "" {
			origin = "codex_cli_rs"
		}
		if ua == "" {
			ua = "codex_cli_rs/" + version
		}
		h.Set("Version", version)
		h.Set("Originator", origin)
		h.Set("User-Agent", ua)
		if r.TurnMetadata != "" {
			h.Set("X-Codex-Turn-Metadata", r.TurnMetadata)
		}
	}
	resp, err := providerhttp.Do(ctx, c.HTTP, "ChatGPT", http.MethodPost, endpoint, h, body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		err := providerhttp.FailureResponse("ChatGPT search", resp)
		// An absent or separately denied tool endpoint must not disable model credentials.
		if resp.StatusCode == 401 || resp.StatusCode == 403 || resp.StatusCode == 404 || resp.StatusCode == 405 {
			e := err.(*provider.Error)
			e.AccountFault = false
			return nil, &alphaEndpointError{e}
		}
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (8<<20)+1))
	if err != nil {
		return nil, provider.NewTransportError("ChatGPT search", err)
	}
	var out struct {
		Output  *string         `json:"output"`
		Results json.RawMessage `json:"results"`
	}
	if len(data) > 8<<20 || json.Unmarshal(data, &out) != nil || out.Output == nil {
		return nil, providerhttp.Broken("ChatGPT search")
	}
	if len(out.Results) > 0 && string(out.Results) != "null" {
		var rows []json.RawMessage
		if json.Unmarshal(out.Results, &rows) != nil {
			return nil, providerhttp.Broken("ChatGPT search")
		}
	}
	return json.RawMessage(data), nil
}
