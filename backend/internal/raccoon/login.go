package raccoon

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"codearts2api/internal/egress"
	"codearts2api/internal/provider"
)

type loginSession struct {
	mu         sync.Mutex
	State      string
	Expires    time.Time
	submitted  bool
	codeDigest [32]byte
	result     json.RawMessage
}

func randomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (c *Client) pruneLoginsLocked(now time.Time) {
	for k, s := range c.logins {
		if now.After(s.Expires) {
			delete(c.logins, k)
		}
	}
}

func (c *Client) BeginLogin(ctx context.Context, scope string) (provider.Login, error) {
	return c.BeginLoopbackLogin(ctx, scope, "")
}

// BeginLoopbackLogin uses only the redirect chosen by the local HTTP server.
func (c *Client) BeginLoopbackLogin(_ context.Context, scope, redirect string) (provider.Login, error) {
	if scope != "" && scope != "cn" {
		return provider.Login{}, invalid("商汤小浣熊仅支持国内版（cn）")
	}
	state, err := randomHex(32)
	if err != nil {
		return provider.Login{}, err
	}
	expires := time.Now().Add(LoginTTL)
	u, err := url.Parse(c.originBase() + AuthorizePath)
	if err != nil {
		return provider.Login{}, err
	}
	q := u.Query()
	q.Set("login_source", "desktop")
	q.Set("appname", "办公小浣熊客户端")
	q.Set("state", state)
	if redirect != "" {
		q.Set("desktop_callback", "loopback")
		q.Set("redirect", redirect)
	}
	u.RawQuery = q.Encode()

	c.loginMu.Lock()
	c.pruneLoginsLocked(time.Now())
	c.logins[state] = &loginSession{
		State:   state,
		Expires: expires,
	}
	c.loginMu.Unlock()

	return provider.Login{
		State:     state,
		URL:       u.String(),
		ExpiresAt: expires.Unix(),
	}, nil
}

func (c *Client) ReleaseLogin(state string) {
	c.loginMu.Lock()
	delete(c.logins, state)
	c.loginMu.Unlock()
}

// CheckLogin reports pending because Raccoon returns the authorization code via
// the custom scheme callback URL (office-raccoon://auth/callback?code=...&state=...).
func (c *Client) CheckLogin(_ context.Context, _ string, state string) (json.RawMessage, bool, error) {
	c.loginMu.Lock()
	s := c.logins[state]
	c.loginMu.Unlock()
	if s == nil {
		return nil, false, invalid("商汤小浣熊授权会话已失效或过期，请重新生成登录链接")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !time.Now().Before(s.Expires) {
		return nil, false, invalid("商汤小浣熊授权会话已过期，请重新生成登录链接")
	}
	if s.submitted && s.result != nil {
		return bytes.Clone(s.result), true, nil
	}
	return nil, false, nil
}

// CheckCallback validates and exchanges a pasted Raccoon OAuth callback URL
// (office-raccoon://auth/callback?code=...&state=... or loopback callback).
// Direct credential JSON import is handled exclusively by /admin/api/provider-import.
func (c *Client) CheckCallback(ctx context.Context, _ string, state, input string) (json.RawMessage, bool, error) {
	c.loginMu.Lock()
	s := c.logins[state]
	c.loginMu.Unlock()
	if s == nil {
		return nil, false, invalid("商汤小浣熊授权会话已失效或过期，请重新生成登录链接")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !time.Now().Before(s.Expires) {
		return nil, false, invalid("商汤小浣熊授权会话已过期，请重新生成登录链接")
	}

	raw := strings.TrimSpace(input)
	if raw == "" {
		if s.submitted {
			if s.result == nil {
				return nil, false, invalid("授权码已提交但未取得凭据，请重新生成登录链接")
			}
			return bytes.Clone(s.result), true, nil
		}
		return nil, false, nil
	}

	code, err := parseCallbackCode(raw, state)
	if err != nil {
		return nil, false, err
	}

	digest := sha256.Sum256([]byte(code))
	if s.submitted {
		if digest != s.codeDigest {
			return nil, false, provider.ErrLoginCallbackConflict
		}
		if s.result == nil {
			return nil, false, invalid("授权码已提交但未取得凭据，请重新生成登录链接")
		}
		return bytes.Clone(s.result), true, nil
	}

	s.submitted = true
	s.codeDigest = digest

	cred, err := c.exchangeAuthCode(ctx, code)
	if err != nil {
		return nil, false, err
	}
	enriched, err := c.enrichCredentials(ctx, cred)
	if err != nil {
		return nil, false, err
	}
	s.result = enriched
	return bytes.Clone(enriched), true, nil
}

func isTrustedCallbackURL(u *url.URL) bool {
	if u == nil {
		return false
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	switch scheme {
	case "office-raccoon":
		return host == "auth" && (u.Path == "/callback" || u.Path == "/callback/")
	case "http":
		return host == "127.0.0.1" || host == "localhost"
	default:
		return false
	}
}

func parseCallbackCode(raw, expectedState string) (string, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return "", invalid("请粘贴完整的回调地址")
	}
	u, err := url.Parse(text)
	if err != nil || !isTrustedCallbackURL(u) {
		return "", invalid("无效的回调地址，请粘贴 office-raccoon://auth/callback?code=...&state=... 完整链接")
	}
	q := u.Query()
	code := strings.TrimSpace(q.Get("code"))
	st := strings.TrimSpace(q.Get("state"))
	if code == "" {
		return "", invalid("回调地址中缺少授权码 code")
	}
	if len(code) > 512 {
		return "", invalid("回调地址中的授权码长度无效")
	}
	if st == "" || st != expectedState {
		return "", invalid("回调地址 state 与当前授权会话不匹配，请使用本次生成的登录链接")
	}
	return code, nil
}

func (c *Client) exchangeAuthCode(ctx context.Context, code string) (Credentials, error) {
	payload, _ := json.Marshal(map[string]string{
		"authorization_code": code,
	})
	u := c.originBase() + AuthPrefix + LoginCodePath
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(payload))
	if err != nil {
		return Credentials{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.effectiveUA())
	c.applyDesktopHeaders(req.Header, "")

	resp, err := egress.Do(c.HTTP, req)
	if err != nil {
		if ctx.Err() != nil {
			return Credentials{}, ctx.Err()
		}
		return Credentials{}, provider.NewTransportError(ProviderName, err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	var env struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &env)
	if env.Code == 200035 {
		return Credentials{}, invalid("授权码已失效，请重新生成登录链接")
	}
	access := stripBearer(env.Data.AccessToken)
	refresh := stripBearer(env.Data.RefreshToken)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || access == "" {
		status := resp.StatusCode
		if status < 400 || status > 599 {
			status = http.StatusBadGateway
		}
		code := ""
		if env.Code != 0 {
			code = strconv.Itoa(env.Code)
		}
		msg := fmt.Sprintf("商汤小浣熊换取凭据失败（HTTP %d）", resp.StatusCode)
		if code != "" {
			msg += "，业务码 " + code
		}
		return Credentials{}, &provider.Error{
			Status:  status,
			Code:    code,
			Message: msg,
		}
	}
	return Credentials{
		AccessToken:  access,
		RefreshToken: refresh,
		Source:       "oauth",
	}, nil
}

func (c *Client) enrichCredentials(ctx context.Context, cred Credentials) (json.RawMessage, error) {
	raw0, err := json.Marshal(cred)
	if err != nil {
		return nil, err
	}
	norm0, _, err := c.Normalize(raw0)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(norm0, &cred)

	info, err := c.fetchUserInfo(ctx, cred)
	if err != nil {
		return nil, err
	}
	if info.UID != "" {
		cred.UID = info.UID
	}
	if info.Name != "" {
		cred.Name = info.Name
	}
	if info.Phone != "" {
		cred.Phone = info.Phone
	}
	if info.DeviceID != "" {
		cred.DeviceID = info.DeviceID
	}
	// Ensure trusted device binding on login so daily 300-credit grants stay eligible.
	if !info.DeviceBound {
		if devID, berr := c.BindDevice(ctx, &cred); berr == nil && devID != "" {
			cred.DeviceID = devID
		}
	}
	finalRaw, err := json.Marshal(cred)
	if err != nil {
		return nil, err
	}
	norm, _, err := c.Normalize(finalRaw)
	if err != nil {
		return nil, err
	}
	return norm, nil
}
