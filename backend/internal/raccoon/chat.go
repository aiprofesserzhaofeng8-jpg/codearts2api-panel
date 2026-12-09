package raccoon

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"codearts2api/internal/chatwire"
	"codearts2api/internal/egress"
	"codearts2api/internal/provider"
	"codearts2api/internal/providerhttp"
)

func declaredThinkingLevel(raw json.RawMessage, allowed []string) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", nil
	}
	var effort string
	if json.Unmarshal(trimmed, &effort) != nil || strings.TrimSpace(effort) == "" {
		return "", invalid("reasoning_effort 必须为非空字符串")
	}
	if len(allowed) == 0 || !slices.Contains(allowed, effort) {
		return "", invalid("当前模型未声明支持该 reasoning_effort 档位，请移除此参数或改用目录声明的档位")
	}
	return effort, nil
}

func deriveSessionAndTurn(hostSession, accountSeed string, messages []json.RawMessage) (string, string) {
	session := strings.TrimSpace(hostSession)
	userCount := 0
	firstUser := ""
	for _, raw := range messages {
		var msg struct {
			Role    string `json:"role"`
			Content any    `json:"content"`
		}
		if json.Unmarshal(raw, &msg) != nil {
			continue
		}
		if strings.EqualFold(msg.Role, "user") {
			userCount++
			if firstUser == "" {
				firstUser = extractMessageText(msg.Content)
			}
		}
	}
	if session == "" {
		seed := accountSeed + "\x00" + firstUser
		if strings.TrimSpace(firstUser) == "" {
			seed = accountSeed + "\x00empty"
		}
		sum := sha256.Sum256([]byte("raccoon-session|" + seed))
		b := make([]byte, 16)
		copy(b, sum[:16])
		b[6] = (b[6] & 0x0f) | 0x40
		b[8] = (b[8] & 0x3f) | 0x80
		h := hex.EncodeToString(b)
		session = h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
	}
	if len(session) > 128 {
		session = session[:128]
	}
	turn := ""
	if userCount > 0 {
		turn = fmt.Sprintf("%s-turn-%d", session, userCount)
	}
	return session, turn
}

func extractMessageText(content any) string {
	switch c := content.(type) {
	case string:
		return strings.TrimSpace(c)
	case []any:
		var b strings.Builder
		for _, item := range c {
			if obj, ok := item.(map[string]any); ok {
				if t, ok := obj["text"].(string); ok {
					b.WriteString(t)
				}
			}
		}
		return strings.TrimSpace(b.String())
	}
	return ""
}

func (c *Client) Stream(ctx context.Context, raw json.RawMessage, r provider.Request, emit func([]byte) error) (streamErr error) {
	norm, _, err := c.Normalize(raw)
	if err != nil {
		return err
	}
	if !providerhttp.ModelID(r.Model) {
		return invalid("型号无效")
	}

	var cred Credentials
	if err := json.Unmarshal(norm, &cred); err != nil {
		return err
	}

	var body map[string]json.RawMessage
	if err := json.Unmarshal(r.Body, &body); err != nil || body == nil {
		return invalid("请求须为 JSON 对象")
	}
	var messages []json.RawMessage
	if err := json.Unmarshal(body["messages"], &messages); err != nil || len(messages) == 0 {
		return invalid("缺少 messages")
	}

	// Capture optional title header before stripping unknown fields (upstream rejects body.title with HTTP 500).
	var turnTitle string
	if tRaw, ok := body["title"]; ok && len(tRaw) > 0 && string(tRaw) != "null" {
		_ = json.Unmarshal(tRaw, &turnTitle)
		delete(body, "title")
	}

	// Forward reasoning_effort as raccoon_thinking_level only when explicitly declared
	// by upstream /model_catalog (params.raccoon_thinking) or administrator policy.
	level, err := declaredThinkingLevel(body["reasoning_effort"], r.ReasoningEfforts)
	if err != nil {
		return err
	}
	delete(body, "raccoon_thinking_level")
	if level != "" {
		body["raccoon_thinking_level"], _ = json.Marshal(level)
	}

	// Strip parameters known to cause upstream 400/500 or degraded reasoning (verified in xhx2api & modelmux).
	delete(body, "reasoning_effort")
	delete(body, "thinking")
	delete(body, "enable_thinking")
	delete(body, "temperature")
	delete(body, "user_report")

	body["model"], _ = json.Marshal(r.Model)
	body["stream"] = json.RawMessage("true")

	reqBytes, err := json.Marshal(body)
	if err != nil {
		return invalid("请求序列化失败")
	}

	chatURL := c.originBase() + LLMPrefix + ChatPath
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, chatURL, bytes.NewReader(reqBytes))
	if err != nil {
		return err
	}

	deviceID := ensureDeviceID(&cred)
	accountSeed := cred.UID
	if accountSeed == "" {
		accountSeed = cred.AccountID
	}
	sessionID, turnID := deriveSessionAndTurn(r.SessionID, accountSeed, messages)

	req.Header.Set("Authorization", "Bearer "+cred.AccessToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("User-Agent", c.effectiveUA())
	c.applyDesktopHeaders(req.Header, deviceID)
	req.Header.Set("X-RACCOON-Call-Kind", "session_turn")
	if sessionID != "" {
		req.Header.Set("X-RACCOON-Session-ID", sessionID)
	}
	if turnID != "" {
		req.Header.Set("X-RACCOON-Turn-ID", turnID)
	}
	if title := strings.TrimSpace(turnTitle); title != "" {
		req.Header.Set("X-RACCOON-Title", title)
	}

	resp, err := egress.Do(c.HTTP, req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return provider.NewTransportError(ProviderName, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return c.classifyChatError(resp)
	}

	mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if mediaType != "text/event-stream" {
		return providerhttp.Broken(ProviderName)
	}

	invalidFrame := func() error { return providerhttp.Broken(ProviderName) }
	gate := chatwire.NewStream(emit, invalidFrame)
	defer gate.Finish(&streamErr)

	return providerhttp.SSE(ctx, resp.Body, ProviderName, func(_ string, b []byte) error {
		trimmed := strings.TrimSpace(string(b))
		if trimmed == "[DONE]" {
			if !gate.End(false) {
				return gate.EndFailure(providerhttp.Broken(ProviderName))
			}
			return providerhttp.End
		}

		var chunk map[string]json.RawMessage
		if err := json.Unmarshal(b, &chunk); err != nil || chunk == nil {
			return providerhttp.Broken(ProviderName)
		}
		if errRaw, ok := chunk["error"]; ok && len(errRaw) > 0 && string(errRaw) != "null" {
			return classifyStreamChunkError(errRaw)
		}

		var choices []chatwire.Choice
		if json.Unmarshal(chunk["choices"], &choices) != nil {
			return invalidFrame()
		}
		if len(choices) == 0 {
			if len(chunk["usage"]) == 0 || string(chunk["usage"]) == "null" {
				return nil
			}
		} else if len(choices) != 1 || choices[0].Index != 0 {
			return invalidFrame()
		}
		return gate.Chunk(b, choices)
	})
}

func (c *Client) classifyChatError(resp *http.Response) error {
	status := resp.StatusCode
	now := time.Now()
	rawBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	rawText := string(rawBytes)
	lower := strings.ToLower(rawText)

	var obj map[string]json.RawMessage
	_ = json.Unmarshal(rawBytes, &obj)
	code := extractErrCode(obj)
	msg := extractErrMsg(obj)

	// 1. Parameter rejection returned as 4xx/5xx: client error, never penalize the account.
	if status >= 400 && isParamError(lower) {
		return &provider.Error{
			Status:  400,
			Code:    code,
			Message: formatRaccoonErr(400, code, msg),
		}
	}

	// 2. Account temporarily restricted by Raccoon anti-abuse (code 200109): rest at least 3 hours.
	if code == "200109" || strings.Contains(rawText, "200109") || strings.Contains(rawText, "账号已临时限制使用") {
		retryAt := now.Add(RestrictedCooldown).Unix()
		if hdrRetry := providerhttp.RetryAt(resp.Header, now); hdrRetry > retryAt {
			retryAt = hdrRetry
		}
		return &provider.Error{
			Status:  429,
			Code:    "200109",
			RetryAt: retryAt,
			Message: formatRaccoonErr(429, "200109", msg),
		}
	}

	// 3. Concurrency limiter (code 200103): brief backoff, do not disable account.
	if code == "200103" || strings.Contains(lower, "limiter_request_error") || strings.Contains(lower, "request exceed max time") {
		retryAt := providerhttp.RetryAt(resp.Header, now)
		if retryAt <= now.Unix() {
			retryAt = now.Add(LimiterRetryWait).Unix()
		}
		return &provider.Error{
			Status:  429,
			Code:    "200103",
			RetryAt: retryAt,
			Message: formatRaccoonErr(429, "200103", msg),
		}
	}

	// 4. Credits exhausted (14018 / quota keywords): cool down until next 04:00 UTC+8.
	if isQuotaExhausted(code, lower) {
		return &provider.Error{
			Status:  429,
			Code:    "point_exhausted",
			RetryAt: nextBeijingReset(now).Unix(),
			Message: formatRaccoonErr(429, code, msg),
		}
	}

	// 5. Auth / session expired -> trigger credential refresh.
	if status == http.StatusUnauthorized || code == "200035" || isSessionDead(lower) {
		return &provider.Error{
			Status:       401,
			Code:         code,
			AccountFault: true,
			Message:      formatRaccoonErr(401, code, msg),
		}
	}

	// 6. Content moderation block.
	if strings.Contains(lower, "blocked") || strings.Contains(lower, "violation") || strings.Contains(rawText, "违规") || strings.Contains(rawText, "敏感") {
		return &provider.Error{
			Status:         status,
			Code:           code,
			ContentBlocked: true,
			Message:        formatRaccoonErr(status, code, msg),
		}
	}

	out := &provider.Error{
		Status:  status,
		Code:    code,
		Message: formatRaccoonErr(status, code, msg),
	}
	if status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable {
		out.RetryAt = providerhttp.RetryAt(resp.Header, now)
	}
	return out
}

func classifyStreamChunkError(raw json.RawMessage) error {
	rawText := string(raw)
	lower := strings.ToLower(rawText)
	var obj map[string]json.RawMessage
	_ = json.Unmarshal(raw, &obj)
	code := extractErrCode(obj)
	msg := extractErrMsg(obj)
	if code == "200109" || strings.Contains(rawText, "200109") {
		return &provider.Error{
			Status:  429,
			Code:    "200109",
			RetryAt: time.Now().Add(RestrictedCooldown).Unix(),
			Message: formatRaccoonErr(429, "200109", msg),
		}
	}
	if code == "200103" || strings.Contains(lower, "limiter_request_error") {
		return &provider.Error{
			Status:  429,
			Code:    "200103",
			RetryAt: time.Now().Add(LimiterRetryWait).Unix(),
			Message: formatRaccoonErr(429, "200103", msg),
		}
	}
	return &provider.Error{
		Status:  502,
		Code:    code,
		Message: formatRaccoonErr(502, code, msg),
	}
}

func extractErrCode(obj map[string]json.RawMessage) string {
	if obj == nil {
		return ""
	}
	if raw, ok := obj["code"]; ok && len(raw) > 0 && string(raw) != "null" {
		var s string
		if json.Unmarshal(raw, &s) == nil && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
		var n float64
		if json.Unmarshal(raw, &n) == nil && n != 0 {
			return strconv.FormatInt(int64(n), 10)
		}
	}
	if sub, ok := obj["error"]; ok && len(sub) > 0 {
		var nested map[string]json.RawMessage
		if json.Unmarshal(sub, &nested) == nil {
			return extractErrCode(nested)
		}
	}
	return ""
}

func extractErrMsg(obj map[string]json.RawMessage) string {
	if obj == nil {
		return ""
	}
	if m := firstString(obj, "message", "msg", "details", "error_msg"); m != "" {
		return m
	}
	if sub, ok := obj["error"]; ok && len(sub) > 0 {
		var nested map[string]json.RawMessage
		if json.Unmarshal(sub, &nested) == nil {
			return firstString(nested, "message", "msg", "details", "error_msg")
		}
	}
	return ""
}

func isParamError(lower string) bool {
	for _, s := range []string{
		"unexpected keyword argument",
		"unexpected keyword",
		"invalid parameter",
		"unsupported parameter",
		"extra fields not permitted",
		"invalid request body",
	} {
		if strings.Contains(lower, s) {
			return true
		}
	}
	return false
}

func isQuotaExhausted(code, lower string) bool {
	if code == "14018" || strings.Contains(lower, "credits exhausted") || strings.Contains(lower, "point_exhausted") {
		return true
	}
	if strings.Contains(lower, "insufficient") {
		for _, w := range []string{"point", "credit", "balance", "quota", "余额", "积分", "额度"} {
			if strings.Contains(lower, w) {
				return true
			}
		}
	}
	for _, pair := range [][2]string{
		{"积分", "不足"}, {"积分", "耗尽"}, {"额度", "不足"}, {"额度", "耗尽"},
		{"余额", "不足"}, {"余额", "耗尽"}, {"quota", "exceeded"}, {"quota", "exhausted"},
	} {
		if strings.Contains(lower, pair[0]) && strings.Contains(lower, pair[1]) {
			return true
		}
	}
	return false
}

func isSessionDead(lower string) bool {
	for _, s := range []string{
		"unauthorized", "invalid token", "token expired", "token is expired",
		"token_expired", "authorization_verify_error", "invalid_grant",
		"登录态已失效", "凭证已失效", "请重新登录",
	} {
		if strings.Contains(lower, s) {
			return true
		}
	}
	return false
}

func nextBeijingReset(now time.Time) time.Time {
	bj := now.In(beijingZone)
	next := time.Date(bj.Year(), bj.Month(), bj.Day(), 4, 0, 0, 0, beijingZone)
	if !next.After(bj) {
		next = next.Add(24 * time.Hour)
	}
	return next
}

func formatRaccoonErr(status int, code, msg string) string {
	out := fmt.Sprintf("商汤小浣熊上游请求失败（HTTP %d）", status)
	if code != "" {
		out += "，业务码 " + code
	}
	if msg != "" && len(msg) < 160 {
		out += "：" + msg
	}
	return out
}
