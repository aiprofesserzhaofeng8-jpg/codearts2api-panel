package raccoon

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"codearts2api/internal/egress"
	"codearts2api/internal/provider"
)

// Refresh rotates the Raccoon access_token / refresh_token pair.
// Primary endpoint is /api/web/auth/v1/refresh with /api/electron/auth/v1/refresh fallback on 404.
func (c *Client) Refresh(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	norm, before, err := c.Normalize(raw)
	if err != nil {
		return nil, err
	}
	if !before.HasRefresh {
		return nil, &provider.Error{
			Status:       401,
			AccountFault: true,
			Message:      "商汤小浣熊凭据缺少 refresh_token，无法自动续期（请使用浏览器授权登录）",
		}
	}
	var cred Credentials
	if err := json.Unmarshal(norm, &cred); err != nil {
		return nil, err
	}

	newAccess, newRefresh, err := c.callRefresh(ctx, AuthPrefix+RefreshPath, cred)
	if err != nil {
		if perr, ok := err.(*provider.Error); ok && perr.Status == http.StatusNotFound {
			newAccess, newRefresh, err = c.callRefresh(ctx, ElectronAuthPref+RefreshPath, cred)
		}
	}
	if err != nil {
		return nil, err
	}

	cred.AccessToken = newAccess
	if newRefresh != "" {
		cred.RefreshToken = newRefresh
	}
	if claims := decodeJWTClaims(newAccess); claims != nil {
		if claims.Exp > 0 {
			cred.ExpiresAtUnix = int64(claims.Exp)
		}
		if uid := extractUIDFromClaims(claims); uid != "" {
			cred.UID = uid
		}
		if name := strings.TrimSpace(claims.Name); name != "" {
			cred.Name = name
		}
	}

	// Best-effort refresh phone & device heartbeat on token renewal.
	if cred.Phone == "" {
		if info, uerr := c.fetchUserInfo(ctx, cred); uerr == nil {
			if info.Phone != "" {
				cred.Phone = info.Phone
			}
			if info.DeviceID != "" {
				cred.DeviceID = info.DeviceID
			}
		}
	}
	_ = c.HeartbeatDevice(ctx, &cred)

	updated, err := json.Marshal(cred)
	if err != nil {
		return nil, err
	}
	normalized, _, err := c.Normalize(updated)
	if err != nil {
		return nil, err
	}
	return normalized, nil
}

func (c *Client) callRefresh(ctx context.Context, path string, cred Credentials) (string, string, error) {
	body, _ := json.Marshal(map[string]string{
		"refresh_token": cred.RefreshToken,
	})
	u := c.originBase() + path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.effectiveUA())
	c.applyDesktopHeaders(req.Header, ensureDeviceID(&cred))

	resp, err := egress.Do(c.HTTP, req)
	if err != nil {
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
		return "", "", provider.NewTransportError(ProviderName, err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	var env struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(respBytes, &env)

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
		msg := fmt.Sprintf("商汤小浣熊续期失败（HTTP %d）", resp.StatusCode)
		if code != "" {
			msg += "，业务码 " + code
		}
		fault := (resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusTooManyRequests) || env.Code == 200035 || env.Code == 200003
		return "", "", &provider.Error{
			Status:       status,
			Code:         code,
			AccountFault: fault,
			Message:      msg,
		}
	}
	return access, refresh, nil
}
