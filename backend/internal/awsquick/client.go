// Package awsquick implements AWS Quick social login and chat.
package awsquick

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"codearts2api/internal/provider"
	"codearts2api/internal/providerhttp"
)

const name = "AWS Quick"
const appVersion = "1.2.4660"

type Client struct {
	HTTP   *http.Client
	logins loginRegistry
}

func New() *Client { return &Client{HTTP: providerhttp.New()} }
func (c *Client) Describe() provider.Descriptor {
	return provider.Descriptor{ID: provider.AWSQuick, Name: name, Available: true, Scopes: []string{"global"}, Login: true}
}

type credential struct {
	Tenant       string `json:"tenant_url"`
	Actor        string `json:"actor_arn"`
	Name         string `json:"name"`
	Region       string `json:"idc_region"`
	ClientID     string `json:"client_id"`
	Secret       string `json:"client_secret"`
	Access       string `json:"access_token"`
	IDToken      string `json:"id_token,omitempty"`
	RefreshToken string `json:"refresh_token"`
	Expires      int64  `json:"expires_at"`
}

var regionPattern = regexp.MustCompile(`^[a-z]{2}-[a-z]+-[1-9][0-9]?$`)
var tenantPattern = regexp.MustCompile(`^[a-z0-9-]+\.dp\.appintegrations\.[a-z0-9-]+\.prod\.plato\.ai\.aws\.dev$`)

func validTenant(origin string) bool {
	u, e := url.Parse(origin)
	return e == nil && u.Scheme == "https" && tenantPattern.MatchString(u.Host) && u.User == nil && (u.Path == "" || u.Path == "/") && u.RawQuery == "" && u.Fragment == ""
}
func invalid(s string) error { return providerhttp.Invalid(name, s) }
func decode(raw json.RawMessage) (credential, error) {
	var a credential
	if json.Unmarshal(raw, &a) != nil || !validTenant(a.Tenant) || !regionPattern.MatchString(a.Region) || a.Access == "" || a.RefreshToken == "" || a.ClientID == "" || a.Secret == "" || a.Actor == "" || a.Expires <= 0 || !providerhttp.Safe(a.Access, a.IDToken, a.Secret, a.RefreshToken, a.ClientID, a.Actor, a.Name) {
		return credential{}, invalid("Quick 授权凭据不完整或端点无效")
	}
	return a, nil
}
func (c *Client) Normalize(raw json.RawMessage) (json.RawMessage, provider.Identity, error) {
	a, e := decode(raw)
	if e != nil {
		return nil, provider.Identity{}, e
	}
	b, e := json.Marshal(a)
	return b, provider.Identity{ID: a.Actor, Name: a.Name, Scope: "global", ExpiresAt: a.Expires, HasRefresh: true}, e
}
func (c *Client) post(ctx context.Context, endpoint string, body any, access string) (map[string]json.RawMessage, error) {
	headers := http.Header{}
	if access != "" {
		headers.Set("Authorization", "Bearer "+access)
	}
	resp, e := providerhttp.Do(ctx, c.HTTP, name, "POST", endpoint, headers, body)
	if e != nil {
		return nil, e
	}
	return providerhttp.JSON(resp, name)
}
func (c *Client) exchange(ctx context.Context, a credential, params map[string]string) (credential, error) {
	params["clientId"] = a.ClientID
	params["clientSecret"] = a.Secret
	m, e := c.post(ctx, "https://oidc."+a.Region+".amazonaws.com/token", params, "")
	if e != nil {
		return a, e
	}
	var secs int64
	if json.Unmarshal(m["expiresIn"], &secs) != nil || secs <= 0 || secs > 30*86400 {
		return a, providerhttp.Broken(name)
	}
	a.Access = providerhttp.Field(m, "accessToken")
	if a.Access == "" {
		return a, providerhttp.Broken(name)
	}
	a.IDToken = providerhttp.Field(m, "idToken")
	if v := providerhttp.Field(m, "refreshToken"); v != "" {
		a.RefreshToken = v
	}
	a.Expires = time.Now().Unix() + secs
	return a, nil
}
func (c *Client) Refresh(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	a, e := decode(raw)
	if e != nil {
		return nil, e
	}
	a, e = c.exchange(ctx, a, map[string]string{"grantType": "refresh_token", "refreshToken": a.RefreshToken})
	if e != nil {
		return nil, e
	}
	return json.Marshal(a)
}
func (c *Client) profile(ctx context.Context, a *credential) error {
	m, e := c.post(ctx, strings.TrimRight(a.Tenant, "/")+"/integration/quick-work/user-info", struct{}{}, a.Access)
	if e != nil {
		return e
	}
	if inner := m["userInfo"]; inner != nil {
		if json.Unmarshal(inner, &m) != nil {
			return providerhttp.Broken(name)
		}
	}
	actor := providerhttp.Field(m, "userArn", "user_arn")
	if actor == "" {
		return providerhttp.Broken(name)
	}
	if a.Actor != "" && a.Actor != actor {
		return invalid("Quick 授权身份不一致")
	}
	a.Actor = actor
	a.Name = providerhttp.Field(m, "displayName", "email", "userName")
	if a.Name == "" {
		a.Name = name
	}
	return nil
}
func (c *Client) PrepareImport(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	a, e := decode(raw)
	if e != nil {
		return nil, e
	}
	if e = c.profile(ctx, &a); e != nil {
		return nil, e
	}
	return json.Marshal(a)
}

var chatModes = [...]struct{ id, label, toolCalling string }{
	{"fast", "Fast", "supported"},
	{"balanced", "Balanced", "supported"},
	{"smart", "Smart", "unsupported"},
}

func (c *Client) Models(ctx context.Context, raw json.RawMessage) ([]provider.Model, error) {
	if _, e := decode(raw); e != nil {
		return nil, e
	}
	models := make([]provider.Model, 0, len(chatModes))
	for _, mode := range chatModes {
		models = append(models, provider.Model{
			ID: mode.id, UpstreamID: mode.id, Name: name + " " + mode.label,
			Scope: "global", Provider: provider.AWSQuick, Source: name, CatalogKind: "configured",
			SupportedProtocols: []provider.Protocol{provider.ChatProtocol}, StreamOnly: true,
			ImageInput: "supported", ToolCalling: mode.toolCalling,
		})
	}
	return models, nil
}
func (c *Client) Credit(context.Context, json.RawMessage) (json.RawMessage, error) {
	return json.RawMessage(`{"kind":"unsupported","available":false,"reason":"Quick 额度查询尚未接入"}`), nil
}
