package raccoon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"codearts2api/internal/egress"
	"codearts2api/internal/provider"
	"codearts2api/internal/providerhttp"
)

// Adapted from ZOO98's PR #24. Keep the upstream ticket on the server.
// No device binding, onboarding grants or retries during interactive claims.
type dailyResponse struct {
	Code *int `json:"code"`
	Data struct {
		Token  string `json:"claim_token"`
		Date   string `json:"business_date"`
		Status string `json:"status"`
	} `json:"data"`
}

func (c *Client) dailyPost(ctx context.Context, raw json.RawMessage, path string, payload map[string]string) (dailyResponse, error) {
	var result dailyResponse
	var cred Credentials
	if json.Unmarshal(raw, &cred) != nil || cred.AccessToken == "" {
		return result, invalid("请重新授权小浣熊账号")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return result, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.originBase()+PointsV2Prefix+path, bytes.NewReader(body))
	if err != nil {
		return result, err
	}
	req.Header.Set("Authorization", "Bearer "+cred.AccessToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.effectiveUA())
	c.applyDesktopHeaders(req.Header, ensureDeviceID(&cred))
	resp, err := egress.Do(c.HTTP, req)
	if err != nil {
		return result, provider.NewTransportError(ProviderName, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == 401 {
		return result, &provider.Error{Status: 401, AccountFault: true, Message: "请重新授权小浣熊账号"}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil || json.Unmarshal(b, &result) != nil || result.Code == nil {
		return dailyResponse{}, providerhttp.Broken(ProviderName)
	}
	switch *result.Code {
	case 1000204:
		return dailyResponse{}, provider.ErrDailyAlreadyClaimed
	case 1000201, 1000202:
		return dailyResponse{}, provider.ErrDailyVerification
	case 1000203, 1000207:
		return dailyResponse{}, provider.ErrDailyExpired
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || *result.Code != 0 {
		return dailyResponse{}, errors.New("领取服务未确认操作")
	}
	return result, nil
}

func (c *Client) PrepareDaily(ctx context.Context, raw json.RawMessage, day string) (string, error) {
	res, err := c.dailyPost(ctx, raw, "/daily-claim/prepare", map[string]string{})
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(res.Data.Token)
	if token == "" || len(token) > 4096 || (res.Data.Date != "" && res.Data.Date != day) {
		return "", provider.ErrDailyExpired
	}
	return token, nil
}

func (c *Client) SubmitDaily(ctx context.Context, raw json.RawMessage, token, proof string) error {
	res, err := c.dailyPost(ctx, raw, "/daily-claim", map[string]string{"claim_token": token, "captcha_param": proof})
	if err != nil {
		return err
	}
	if res.Data.Status != "claimed" {
		return errors.New("上游未确认今日领取")
	}
	return nil
}
