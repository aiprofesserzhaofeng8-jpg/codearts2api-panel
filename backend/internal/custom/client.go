// Package custom provides administrator-configured Chat Completions channels.
// No built-in provider credentials or endpoint overrides are accepted here.
package custom

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"

	"codearts2api/internal/chatwire"
	"codearts2api/internal/egress"
	"codearts2api/internal/provider"
	"codearts2api/internal/providerhttp"
)

const name = "自定义渠道"

type Client struct{ http *http.Client }

func New() *Client { return &Client{http: directClient()} }
func (*Client) Describe() provider.Descriptor {
	return provider.Descriptor{ID: provider.Custom, Name: name, Available: true, Scopes: []string{}}
}

type credential struct {
	Channel string `json:"channel_id"`
	Base    string `json:"base_url"`
	Key     string `json:"api_key"`
}

func parse(raw json.RawMessage) (credential, error) {
	var a credential
	if json.Unmarshal(raw, &a) != nil || a.Channel == "" || len(a.Channel) > 32 || !hostLabel.MatchString(strings.ReplaceAll(a.Channel, "_", "-")) {
		return a, providerhttp.Invalid(name, "渠道身份无效")
	}
	base, err := apiBase(a.Base)
	if err != nil {
		return a, providerhttp.Invalid(name, errDestination.Error())
	}
	a.Base = base
	if len(a.Key) == 0 || len(a.Key) > 4096 || strings.IndexFunc(a.Key, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return a, providerhttp.Invalid(name, "请填写有效的 API 密钥")
	}
	return a, nil
}

func (*Client) Normalize(raw json.RawMessage) (json.RawMessage, provider.Identity, error) {
	a, err := parse(raw)
	if err != nil {
		return nil, provider.Identity{}, err
	}
	b, err := json.Marshal(a)
	return b, provider.Identity{ID: a.Channel, Scope: a.Channel, NonExpiring: true}, err
}

// ConfigureChannel accepts a server-issued ID on creation. A key change must
// reuse the stored destination; the caller cannot redirect an existing secret.
func (c *Client) ConfigureChannel(id, base, key string, previous json.RawMessage) (json.RawMessage, error) {
	if previous != nil {
		old, err := parse(previous)
		if err != nil || old.Channel != id || base != "" {
			return nil, providerhttp.Invalid(name, "更换地址请新建渠道")
		}
		base = old.Base
	}
	b, err := json.Marshal(credential{id, base, key})
	if err != nil {
		return nil, err
	}
	raw, _, err := c.Normalize(b)
	return raw, err
}

func (*Client) ChannelBase(raw json.RawMessage) string {
	a, err := parse(raw)
	if err != nil {
		return ""
	}
	return a.Base
}

func (*Client) Refresh(context.Context, json.RawMessage) (json.RawMessage, error) {
	return nil, providerhttp.Invalid(name, "请在账号池更换密钥")
}
func (*Client) Credit(context.Context, json.RawMessage) (json.RawMessage, error) {
	return nil, providerhttp.Invalid(name, "不支持额度查询")
}

func (c *Client) request(ctx context.Context, a credential, method, endpoint string, body any) (*http.Response, error) {
	if egress.ProxyBound(ctx) {
		return nil, providerhttp.Invalid(name, "仅支持直连，请解除代理绑定")
	}
	headers := http.Header{"Authorization": {"Bearer " + a.Key}, "User-Agent": {"CodeArts2API-Panel"}}
	resp, err := providerhttp.Do(ctx, c.http, name, method, a.Base+endpoint, headers, body)
	if errors.Is(err, errDestination) {
		return nil, providerhttp.Invalid(name, errDestination.Error())
	}
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, providerhttp.FailureResponse(name, resp)
	}
	return resp, nil
}

var modelID = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._:+@-]*(/[A-Za-z0-9_][A-Za-z0-9._:+@-]*)*$`)

func channelModel(a credential, id string) (provider.Model, bool) {
	if len(id) > 200 || !modelID.MatchString(id) || strings.Contains(id, a.Key) {
		return provider.Model{}, false
	}
	return provider.Model{ID: provider.ModelID(provider.Custom, a.Channel, id), Name: id, UpstreamID: id, Provider: provider.Custom, Scope: a.Channel, SupportedProtocols: []provider.Protocol{provider.ChatProtocol}, StreamOnly: true}, true
}

// ConfiguredModels uses the same identifier checks as discovery, without a network request.
func (*Client) ConfiguredModels(raw json.RawMessage, ids []string) ([]provider.Model, error) {
	a, err := parse(raw)
	if err != nil {
		return nil, err
	}
	out := make([]provider.Model, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		m, ok := channelModel(a, id)
		if !ok || seen[id] {
			return nil, providerhttp.Invalid(name, "上游型号无效或重复")
		}
		m.CatalogKind = "configured"
		out = append(out, m)
		seen[id] = true
	}
	return out, nil
}

func (c *Client) Models(ctx context.Context, raw json.RawMessage) ([]provider.Model, error) {
	a, err := parse(raw)
	if err != nil {
		return nil, err
	}
	resp, err := c.request(ctx, a, http.MethodGet, "/models", nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	const limit = 2 << 20
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, provider.NewTransportError(name, err)
	}
	var catalog struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
		Error json.RawMessage `json:"error"`
	}
	if len(b) > limit || json.Unmarshal(b, &catalog) != nil || catalog.Data == nil || len(catalog.Data) > 2048 || catalog.Error != nil && string(catalog.Error) != "null" {
		return nil, providerhttp.Broken(name)
	}
	seen := map[string]bool{}
	models := make([]provider.Model, 0, len(catalog.Data))
	for _, m := range catalog.Data {
		model, ok := channelModel(a, m.ID)
		if !ok {
			return nil, providerhttp.Broken(name)
		}
		if seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		models = append(models, model)
	}
	return models, nil
}

func (c *Client) Stream(ctx context.Context, raw json.RawMessage, r provider.Request, emit func([]byte) error) error {
	a, err := parse(raw)
	if err != nil {
		return err
	}
	if !modelID.MatchString(r.Model) {
		return providerhttp.Invalid(name, "型号无效")
	}
	body, err := chatwire.EncodeQualified(r, name)
	if err != nil {
		return err
	}
	resp, err := c.request(ctx, a, http.MethodPost, "/chat/completions", body)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	return chatwire.Decode(ctx, resp.Body, name, emit)
}
