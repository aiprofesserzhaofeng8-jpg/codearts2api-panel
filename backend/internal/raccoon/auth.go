package raccoon

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"unicode"

	"codearts2api/internal/egress"
	"codearts2api/internal/provider"
	"codearts2api/internal/providerhttp"
)

func invalid(msg string) error {
	return providerhttp.Invalid(ProviderName, msg)
}

func stripBearer(v string) string {
	s := strings.TrimSpace(v)
	if len(s) >= 7 && strings.EqualFold(s[:7], "bearer ") {
		return strings.TrimSpace(s[7:])
	}
	return s
}

func firstString(m map[string]json.RawMessage, keys ...string) string {
	for _, k := range keys {
		raw, ok := m[k]
		if !ok || len(raw) == 0 || string(raw) == "null" {
			continue
		}
		var s string
		if json.Unmarshal(raw, &s) == nil && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func firstInt64(m map[string]json.RawMessage, keys ...string) int64 {
	for _, k := range keys {
		raw, ok := m[k]
		if !ok || len(raw) == 0 || string(raw) == "null" {
			continue
		}
		var n float64
		if json.Unmarshal(raw, &n) == nil && n > 0 {
			v := int64(n)
			if v > 1e12 {
				v /= 1000
			}
			return v
		}
		var s string
		if json.Unmarshal(raw, &s) == nil {
			if n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil && n > 0 {
				if n > 1e12 {
					n /= 1000
				}
				return n
			}
		}
	}
	return 0
}

type jwtClaims struct {
	Exp    float64 `json:"exp"`
	Sid    string  `json:"sid"`
	Iss    string  `json:"iss"`
	Sub    string  `json:"sub"`
	ID     string  `json:"id"`
	UserID string  `json:"user_id"`
	Name   string  `json:"name"`
	Phone  string  `json:"phone"`
}

func decodeJWTClaims(token string) *jwtClaims {
	parts := strings.Split(stripBearer(token), ".")
	if len(parts) < 2 || parts[1] == "" {
		return nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		raw, err = base64.URLEncoding.DecodeString(parts[1])
		if err != nil {
			return nil
		}
	}
	var c jwtClaims
	if json.Unmarshal(raw, &c) != nil {
		return nil
	}
	return &c
}

func hexToDecimal(val string) string {
	s := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(val, "0x"), "0X"))
	if s == "" {
		return ""
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return ""
		}
	}
	bi, ok := new(big.Int).SetString(s, 16)
	if !ok {
		return ""
	}
	return bi.String()
}

func extractUIDFromClaims(c *jwtClaims) string {
	if c == nil {
		return ""
	}
	for _, k := range []string{c.Sid, c.Iss} {
		if dec := hexToDecimal(k); dec != "" {
			return dec
		}
	}
	for _, k := range []string{c.Sub, c.ID, c.UserID} {
		if s := strings.TrimSpace(k); s != "" {
			return s
		}
	}
	return ""
}

func maskPhone(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	digits := b.String()
	if strings.HasPrefix(digits, "0086") && len(digits)-4 >= 7 {
		digits = digits[4:]
	} else if strings.HasPrefix(digits, "86") && len(digits)-2 >= 7 {
		digits = digits[2:]
	}
	if len(digits) < 11 {
		if strings.Contains(raw, "****") && len(strings.TrimSpace(raw)) >= 11 {
			return strings.TrimSpace(raw)
		}
		return ""
	}
	return digits[:3] + "****" + digits[len(digits)-4:]
}

// Normalize accepts flat or auth/account-nested Raccoon credentials (compatible
// with xhx2api, Magpie plugin-auth export, and standard OAuth JSON).
func (c *Client) Normalize(raw json.RawMessage) (json.RawMessage, provider.Identity, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return nil, provider.Identity{}, invalid("凭据须为 JSON 对象")
	}

	for _, wrap := range []string{"auth", "account", "data"} {
		if sub, ok := m[wrap]; ok && len(sub) > 0 && string(sub) != "null" {
			var nested map[string]json.RawMessage
			if json.Unmarshal(sub, &nested) == nil && nested != nil {
				if firstString(nested, "access_token", "accessToken", "access", "token") != "" {
					m = nested
					break
				}
			}
		}
	}

	access := stripBearer(firstString(m, "access_token", "accessToken", "access", "token"))
	if access == "" {
		return nil, provider.Identity{}, invalid("缺少 access_token")
	}
	refresh := stripBearer(firstString(m, "refresh_token", "refreshToken", "refresh"))
	claims := decodeJWTClaims(access)

	exp := firstInt64(m, "expires_at_unix", "expires_at", "expiresAt", "expires")
	if exp == 0 && claims != nil && claims.Exp > 0 {
		exp = int64(claims.Exp)
	}

	uid := firstString(m, "uid", "user_id", "userId")
	if uid == "" {
		uid = extractUIDFromClaims(claims)
	}
	name := firstString(m, "name", "display_name", "nickname")
	if name == "" && claims != nil {
		name = strings.TrimSpace(claims.Name)
	}
	accountID := firstString(m, "account_id", "accountId")
	if accountID == "" {
		if name != "" {
			accountID = name
		} else if uid != "" {
			accountID = "Raccoon-" + uid
		}
	}
	phone := maskPhone(firstString(m, "phone", "cardName", "card_name"))
	if phone == "" && claims != nil {
		phone = maskPhone(claims.Phone)
	}

	cred := Credentials{
		AccessToken:    access,
		RefreshToken:   refresh,
		ExpiresAtUnix:  exp,
		UID:            uid,
		AccountID:      accountID,
		Name:           name,
		Phone:          phone,
		ClientDeviceID: firstString(m, "client_device_id", "clientDeviceId"),
		DeviceID:       firstString(m, "device_id", "deviceId"),
		Source:         firstString(m, "source"),
	}
	ensureDeviceID(&cred)

	displayName := cred.Phone
	if displayName == "" {
		displayName = cred.Name
	}
	if displayName == "" {
		displayName = cred.AccountID
	}
	if displayName == "" {
		displayName = ProviderName
	}

	identityID := cred.UID
	if identityID == "" {
		identityID = cred.AccountID
	}
	if identityID == "" {
		identityID = stableClientDeviceID(cred.AccessToken)
	}

	norm, err := json.Marshal(cred)
	if err != nil {
		return nil, provider.Identity{}, err
	}
	return norm, provider.Identity{
		ID:         identityID,
		Name:       displayName,
		Scope:      "cn",
		ExpiresAt:  cred.ExpiresAtUnix,
		HasRefresh: cred.RefreshToken != "",
	}, nil
}

type userInfoResult struct {
	UID             string
	Name            string
	Phone           string
	DeviceBound     bool
	DeviceID        string
	HasDevice       bool
	NeedsBind       bool
	NeedsRelogin    bool
	DeviceBindState string
}

func (c *Client) fetchUserInfo(ctx context.Context, cred Credentials) (userInfoResult, error) {
	u := c.originBase() + AuthPrefix + UserInfoPath
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return userInfoResult{}, err
	}
	req.Header.Set("Authorization", "Bearer "+cred.AccessToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.effectiveUA())
	c.applyDesktopHeaders(req.Header, ensureDeviceID(&cred))

	resp, err := egress.Do(c.HTTP, req)
	if err != nil {
		if ctx.Err() != nil {
			return userInfoResult{}, ctx.Err()
		}
		return userInfoResult{}, provider.NewTransportError(ProviderName, err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return userInfoResult{}, &provider.Error{
			Status:       resp.StatusCode,
			AccountFault: true,
			Message:      "商汤小浣熊登录态已失效，请重新登录",
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return userInfoResult{}, providerhttp.Failure(ProviderName, resp.StatusCode)
	}

	var env struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			ID            any    `json:"id"`
			UID           string `json:"uid"`
			Name          string `json:"name"`
			Nickname      string `json:"nickname"`
			Phone         string `json:"phone"`
			Mobile        string `json:"mobile"`
			TrustedDevice *struct {
				Bound           bool   `json:"bound"`
				DeviceID        string `json:"device_id"`
				NeedsBind       bool   `json:"needs_bind"`
				NeedsRelogin    bool   `json:"needs_relogin"`
				DeviceBindState string `json:"device_bind_state"`
			} `json:"trusted_device"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return userInfoResult{}, providerhttp.Broken(ProviderName)
	}
	if env.Code != 0 {
		fault := env.Code == 200035 || env.Code == 200003 || strings.Contains(strings.ToLower(env.Message), "auth")
		code := strconv.Itoa(env.Code)
		return userInfoResult{}, &provider.Error{
			Status:       401,
			Code:         code,
			AccountFault: fault,
			Message:      fmt.Sprintf("商汤小浣熊身份核验失败（业务码 %s）", code),
		}
	}

	out := userInfoResult{
		UID:   strings.TrimSpace(env.Data.UID),
		Name:  strings.TrimSpace(env.Data.Name),
		Phone: maskPhone(env.Data.Phone),
	}
	if out.Phone == "" {
		out.Phone = maskPhone(env.Data.Mobile)
	}
	if out.Name == "" {
		out.Name = strings.TrimSpace(env.Data.Nickname)
	}
	if out.UID == "" && env.Data.ID != nil {
		switch v := env.Data.ID.(type) {
		case string:
			out.UID = strings.TrimSpace(v)
		case float64:
			out.UID = strconv.FormatInt(int64(v), 10)
		}
	}
	if env.Data.TrustedDevice != nil {
		out.HasDevice = true
		out.DeviceBound = env.Data.TrustedDevice.Bound
		out.DeviceID = strings.TrimSpace(env.Data.TrustedDevice.DeviceID)
		out.NeedsBind = env.Data.TrustedDevice.NeedsBind
		out.NeedsRelogin = env.Data.TrustedDevice.NeedsRelogin
		out.DeviceBindState = strings.TrimSpace(env.Data.TrustedDevice.DeviceBindState)
	}
	return out, nil
}
