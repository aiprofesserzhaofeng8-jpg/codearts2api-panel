package raccoon

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/egress"
	"codearts2api/internal/provider"
	"codearts2api/internal/providerhttp"
)

var beijingZone = time.FixedZone("UTC+8", 8*3600)

type balanceData struct {
	Available float64
	Daily     float64
	Monthly   float64
	Reward    float64
	Topup     float64
	HasDaily  bool
}

type incomeBill struct {
	BillID    string
	BizType   string
	EventName string
	Points    float64
	CreatedAt string
	ExpireAt  time.Time
}

func parseRaccoonTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func (c *Client) fetchBalance(ctx context.Context, cred Credentials) (balanceData, error) {
	u := c.originBase() + PointsV1Prefix + BalancePath
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return balanceData{}, err
	}
	req.Header.Set("Authorization", "Bearer "+cred.AccessToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.effectiveUA())
	c.applyDesktopHeaders(req.Header, ensureDeviceID(&cred))

	resp, err := egress.Do(c.HTTP, req)
	if err != nil {
		if ctx.Err() != nil {
			return balanceData{}, ctx.Err()
		}
		return balanceData{}, provider.NewTransportError(ProviderName, err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if resp.StatusCode == http.StatusUnauthorized {
		return balanceData{}, &provider.Error{Status: 401, AccountFault: true, Message: "商汤小浣熊登录态已失效"}
	}
	// /points/v1/balance may return 403 for certain OAuth sign-ins; fall back to /office/v3/setting_info.
	if resp.StatusCode == http.StatusForbidden {
		return c.fetchBalanceFromSettingInfo(ctx, cred)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return balanceData{}, providerhttp.Failure(ProviderName, resp.StatusCode)
	}

	var env struct {
		Code int            `json:"code"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil || env.Data == nil {
		return c.fetchBalanceFromSettingInfo(ctx, cred)
	}
	avail, ok := parseFloatAny(env.Data["available_points"])
	if !ok {
		return c.fetchBalanceFromSettingInfo(ctx, cred)
	}
	daily, hasDaily := parseFloatAny(env.Data["daily_points"])
	monthly, _ := parseFloatAny(env.Data["monthly_points"])
	reward, _ := parseFloatAny(env.Data["reward_points"])
	topup, _ := parseFloatAny(env.Data["topup_points"])
	return balanceData{
		Available: avail,
		Daily:     daily,
		Monthly:   monthly,
		Reward:    reward,
		Topup:     topup,
		HasDaily:  hasDaily,
	}, nil
}

func (c *Client) fetchBalanceFromSettingInfo(ctx context.Context, cred Credentials) (balanceData, error) {
	data, err := c.fetchSettingInfo(ctx, cred)
	if err != nil {
		return balanceData{}, err
	}
	for _, key := range []string{"available_points", "points", "remain_points", "credit_balance"} {
		if v, ok := parseFloatAny(data[key]); ok {
			return balanceData{Available: v}, nil
		}
	}
	if pts, ok := data["points_info"].(map[string]any); ok {
		if v, ok := parseFloatAny(pts["available_points"]); ok {
			daily, hasDaily := parseFloatAny(pts["daily_points"])
			return balanceData{Available: v, Daily: daily, HasDaily: hasDaily}, nil
		}
	}
	return balanceData{}, providerhttp.Broken(ProviderName)
}

func (c *Client) fetchSettingInfo(ctx context.Context, cred Credentials) (map[string]any, error) {
	u := c.originBase() + OfficeV3Prefix + SettingInfoPath
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+cred.AccessToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.effectiveUA())
	c.applyDesktopHeaders(req.Header, ensureDeviceID(&cred))

	resp, err := egress.Do(c.HTTP, req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, provider.NewTransportError(ProviderName, err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, &provider.Error{Status: 401, AccountFault: true, Message: "商汤小浣熊登录态已失效"}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, providerhttp.Failure(ProviderName, resp.StatusCode)
	}
	var env struct {
		Code int            `json:"code"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil || env.Data == nil {
		return nil, providerhttp.Broken(ProviderName)
	}
	return env.Data, nil
}

// fetchIncomeBills reads income bills from /points/v2/bills first (desktop client
// endpoint that works for OAuth sign-ins), falling back to /points/v1/bills if v2 refuses.
func (c *Client) fetchIncomeBills(ctx context.Context, cred Credentials) ([]incomeBill, error) {
	bills, err := c.fetchIncomeBillsV2(ctx, cred)
	if err == nil {
		return bills, nil
	}
	return c.fetchIncomeBillsV1(ctx, cred)
}

func (c *Client) fetchIncomeBillsV2(ctx context.Context, cred Credentials) ([]incomeBill, error) {
	var all []incomeBill
	cursor := ""
	for page := 0; page < 5; page++ {
		u := c.originBase() + PointsV2Prefix + BillsPath + "?type=income&limit=100"
		if cursor != "" {
			u += "&cursor=" + cursor
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+cred.AccessToken)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", c.effectiveUA())
		c.applyDesktopHeaders(req.Header, ensureDeviceID(&cred))

		resp, err := egress.Do(c.HTTP, req)
		if err != nil {
			return nil, err
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, providerhttp.Failure(ProviderName, resp.StatusCode)
		}
		var env struct {
			Code int `json:"code"`
			Data struct {
				Items      []map[string]any `json:"items"`
				NextCursor string           `json:"next_cursor"`
				HasMore    bool             `json:"has_more"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &env); err != nil {
			return nil, providerhttp.Broken(ProviderName)
		}
		for _, item := range env.Data.Items {
			all = append(all, decodeBillItem(item))
		}
		if env.Data.NextCursor == "" || !env.Data.HasMore || len(env.Data.Items) == 0 {
			break
		}
		cursor = env.Data.NextCursor
	}
	return all, nil
}

func (c *Client) fetchIncomeBillsV1(ctx context.Context, cred Credentials) ([]incomeBill, error) {
	u := c.originBase() + PointsV1Prefix + BillsPath + "?paging.limit=100&type=income"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+cred.AccessToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.effectiveUA())
	c.applyDesktopHeaders(req.Header, ensureDeviceID(&cred))

	resp, err := egress.Do(c.HTTP, req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, providerhttp.Failure(ProviderName, resp.StatusCode)
	}
	var env struct {
		Code int `json:"code"`
		Data struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, providerhttp.Broken(ProviderName)
	}
	out := make([]incomeBill, 0, len(env.Data.Items))
	for _, item := range env.Data.Items {
		out = append(out, decodeBillItem(item))
	}
	return out, nil
}

func decodeBillItem(item map[string]any) incomeBill {
	pts, _ := parseFloatAny(item["points"])
	exp, _ := parseRaccoonTime(stringAny(item["expire_at"]))
	return incomeBill{
		BillID:    strings.TrimSpace(stringAny(item["bill_id"])),
		BizType:   strings.TrimSpace(stringAny(item["biz_type"])),
		EventName: strings.TrimSpace(stringAny(item["event_name"])),
		Points:    pts,
		CreatedAt: strings.TrimSpace(stringAny(item["created_at"])),
		ExpireAt:  exp,
	}
}

func (c *Client) Credit(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	norm, _, err := c.Normalize(raw)
	if err != nil {
		return nil, err
	}
	var cred Credentials
	if err := json.Unmarshal(norm, &cred); err != nil {
		return nil, err
	}

	bal, err := c.fetchBalance(ctx, cred)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	bills, _ := c.fetchIncomeBills(ctx, cred)

	// Calculate unexpired daily grant face value & earliest expiry.
	var dailyUnexpired float64
	var totalUnexpired float64
	var earliestExp time.Time
	var earliestPts float64
	for _, b := range bills {
		if b.Points <= 0 {
			continue
		}
		if !b.ExpireAt.IsZero() && b.ExpireAt.Before(now) {
			continue
		}
		totalUnexpired += b.Points
		if b.BizType == "daily_grant" {
			dailyUnexpired += b.Points
			if !b.ExpireAt.IsZero() && (earliestExp.IsZero() || b.ExpireAt.Before(earliestExp)) {
				earliestExp = b.ExpireAt
				earliestPts = b.Points
			}
		}
	}

	total := totalUnexpired
	if total < bal.Available {
		total = bal.Available
	}
	if total == 0 && bal.Available == 0 && bal.HasDaily {
		total = DailyPoolFallbackCap
	}
	used := total - bal.Available
	if used < 0 {
		used = 0
	}
	pct := 0.0
	if total > 0 {
		pct = (used / total) * 100
	}

	info := accounts.CreditInfo{
		Available:       true,
		Kind:            "credits",
		Unit:            "credits",
		Status:          "active",
		PackageName:     "商汤小浣熊积分",
		UpdatedAt:       now.Unix(),
		Total:           total,
		Used:            used,
		Remaining:       bal.Available,
		Percent:         pct,
		Expiring:        earliestPts,
		IsCreditPackage: true,
	}
	if !earliestExp.IsZero() {
		info.ResetDate = earliestExp.In(beijingZone).Format("2006-01-02 15:04")
	}
	if bal.HasDaily {
		dailyLimit := dailyUnexpired
		if dailyLimit < bal.Daily {
			dailyLimit = DailyPoolFallbackCap
		}
		dailyUsed := dailyLimit - bal.Daily
		if dailyUsed < 0 {
			dailyUsed = 0
		}
		info.Basic = &accounts.CreditCategory{
			Total:    dailyLimit,
			Used:     dailyUsed,
			Expiring: earliestPts,
		}
	}
	bonusRemain := bal.Reward + bal.Monthly + bal.Topup
	if bonusRemain > 0 {
		info.Bonus = &accounts.CreditCategory{
			Total: bonusRemain,
			Used:  0,
		}
	}
	return json.Marshal(info)
}

func hasDailyGrantToday(bills []incomeBill, now time.Time) (float64, bool) {
	today := now.In(beijingZone).Format("2006-01-02")
	var total float64
	found := false
	for _, b := range bills {
		if b.BizType != "daily_grant" || b.Points <= 0 {
			continue
		}
		if t, ok := parseRaccoonTime(b.CreatedAt); ok {
			if t.In(beijingZone).Format("2006-01-02") == today {
				total += b.Points
				found = true
			}
		} else if strings.HasPrefix(b.CreatedAt, today) {
			total += b.Points
			found = true
		}
	}
	return total, found
}

type dailyPointClaimState struct {
	Present               bool
	Enabled               bool
	Status                string
	Points                float64
	BusinessDateTimestamp int64
}

func parseDailyPointClaim(data map[string]any) dailyPointClaimState {
	if data == nil {
		return dailyPointClaimState{}
	}
	raw, ok := data["daily_point_claim"].(map[string]any)
	if !ok || raw == nil {
		return dailyPointClaimState{}
	}
	st := dailyPointClaimState{
		Present: true,
		Status:  strings.ToLower(strings.TrimSpace(stringAny(raw["status"]))),
	}
	if enabled, ok := raw["enabled"].(bool); ok {
		st.Enabled = enabled
	}
	if pts, ok := parseFloatAny(raw["points"]); ok && pts > 0 {
		st.Points = pts
	} else {
		st.Points = DailyGrantPerDay
	}
	if ts, ok := parseFloatAny(raw["business_date_timestamp"]); ok && ts > 0 {
		st.BusinessDateTimestamp = int64(ts)
	}
	return st
}

// nextBeijingClaimWindow returns the next Beijing 00:10 timestamp so background
// auto-claim does not repeatedly hammer upstream when human verification is required.
func nextBeijingClaimWindow(now time.Time) int64 {
	bj := now.In(beijingZone)
	nextDay := time.Date(bj.Year(), bj.Month(), bj.Day()+1, 0, 10, 0, 0, beijingZone)
	return nextDay.Unix()
}

func (c *Client) ensureTrustedDeviceIfNeeded(ctx context.Context, cred *Credentials) {
	info, err := c.fetchUserInfo(ctx, *cred)
	if err != nil {
		return
	}
	if info.HasDevice && !info.DeviceBound && !info.NeedsRelogin && (info.NeedsBind || info.DeviceBindState == "" || info.DeviceBindState == "unbound") {
		_, _ = c.BindDevice(ctx, cred)
	}
}

// DailyStatus checks setting_info.daily_point_claim first (2026-12 upstream flow),
// falling back to today's daily_grant in income bills for legacy accounts.
func (c *Client) DailyStatus(ctx context.Context, raw json.RawMessage) (provider.RewardResult, error) {
	norm, _, err := c.Normalize(raw)
	if err != nil {
		return provider.RewardResult{}, err
	}
	var cred Credentials
	if err := json.Unmarshal(norm, &cred); err != nil {
		return provider.RewardResult{}, err
	}

	if settingData, serr := c.fetchSettingInfo(ctx, cred); serr == nil {
		if dpc := parseDailyPointClaim(settingData); dpc.Present {
			pts := dpc.Points
			switch dpc.Status {
			case "claimed":
				return provider.RewardResult{
					State:   "already_claimed",
					Message: fmt.Sprintf("今日每日积分已领取 +%g", pts),
					Credits: &pts,
				}, nil
			case "claimable":
				return provider.RewardResult{
					State:               "claimable",
					Message:             fmt.Sprintf("今日有 +%g 每日积分待验证领取（请点击「验证领取」在面板内完成）", pts),
					Credits:             &pts,
					InteractiveRequired: true,
				}, nil
			default:
				return provider.RewardResult{
					State:   "unavailable",
					Message: "今日每日积分暂不可领取",
				}, nil
			}
		}
	}

	bills, err := c.fetchIncomeBills(ctx, cred)
	if err != nil {
		return provider.RewardResult{State: "unknown", Message: "积分流水暂不可读，稍后重试"}, err
	}
	if pts, ok := hasDailyGrantToday(bills, time.Now()); ok {
		return provider.RewardResult{
			State:   "already_claimed",
			Message: fmt.Sprintf("今日每日积分已入账 +%g", pts),
			Credits: &pts,
		}, nil
	}
	return provider.RewardResult{
		State:   "claimable",
		Message: "今日每日积分尚未入账，可触发签到/心跳检查",
	}, nil
}

func (c *Client) claimOnboardingGrant(ctx context.Context, cred Credentials, path, platform, version string) bool {
	u := c.originBase() + path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader([]byte("{}")))
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+cred.AccessToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.effectiveUA())
	c.applyDesktopHeaders(req.Header, ensureDeviceID(&cred))
	if platform != "" {
		req.Header.Set("x-client-platform", platform)
	}
	if version != "" {
		req.Header.Set("x-client-version", version)
	}
	resp, err := egress.Do(c.HTTP, req)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 128<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return false
	}
	var env struct {
		Code int `json:"code"`
		Data struct {
			Granted bool `json:"granted"`
		} `json:"data"`
	}
	return json.Unmarshal(body, &env) == nil && env.Code == 0 && env.Data.Granted
}

// ClaimDaily checks setting_info.daily_point_claim first. When upstream requires
// human verification (status="claimable"), it does NOT send a doomed bare
// daily-claim request; instead it performs safe device heartbeat/onboarding checks
// and defers the next automatic check to the next Beijing day (00:10 CST).
func (c *Client) ClaimDaily(ctx context.Context, raw json.RawMessage) (provider.RewardResult, error) {
	norm, _, err := c.Normalize(raw)
	if err != nil {
		return provider.RewardResult{}, err
	}
	var cred Credentials
	if err := json.Unmarshal(norm, &cred); err != nil {
		return provider.RewardResult{}, err
	}

	now := time.Now()
	if settingData, serr := c.fetchSettingInfo(ctx, cred); serr == nil {
		if dpc := parseDailyPointClaim(settingData); dpc.Present {
			pts := dpc.Points
			switch dpc.Status {
			case "claimed":
				_ = c.HeartbeatDevice(ctx, &cred)
				extra := c.claimExtraOnboarding(ctx, cred)
				msg := fmt.Sprintf("今日每日积分已领取 +%g", pts)
				if extra != "" {
					msg += "；" + extra
				}
				return provider.RewardResult{
					State:   "already_claimed",
					Message: msg,
					Credits: &pts,
				}, nil
			case "claimable":
				c.ensureTrustedDeviceIfNeeded(ctx, &cred)
				_ = c.HeartbeatDevice(ctx, &cred)
				extra := c.claimExtraOnboarding(ctx, cred)
				msg := fmt.Sprintf("需完成人机验证领取今日 +%g 每日积分（请点击「验证领取」在面板内完成，或前往小浣熊官网手动领取）", pts)
				if extra != "" {
					msg = extra + "；" + msg
				}
				return provider.RewardResult{
					State:               "claimable",
					Message:             msg,
					Credits:             &pts,
					NextClaimAt:         nextBeijingClaimWindow(now),
					InteractiveRequired: true,
				}, nil
			default:
				return provider.RewardResult{
					State:       "unavailable",
					Message:     "今日每日积分暂不可领取",
					NextClaimAt: nextBeijingClaimWindow(now),
				}, nil
			}
		}
	}

	if beforeBills, berr := c.fetchIncomeBills(ctx, cred); berr == nil {
		if pts, ok := hasDailyGrantToday(beforeBills, now); ok {
			_ = c.HeartbeatDevice(ctx, &cred)
			extra := c.claimExtraOnboarding(ctx, cred)
			msg := fmt.Sprintf("今日每日积分已入账 +%g", pts)
			if extra != "" {
				msg += "；" + extra
			}
			return provider.RewardResult{
				State:   "already_claimed",
				Message: msg,
				Credits: &pts,
			}, nil
		}
	}

	c.ensureTrustedDeviceIfNeeded(ctx, &cred)
	_ = c.HeartbeatDevice(ctx, &cred)
	_, _ = c.fetchSettingInfo(ctx, cred)
	extra := c.claimExtraOnboarding(ctx, cred)

	bills, err := c.fetchIncomeBills(ctx, cred)
	if err != nil {
		return provider.RewardResult{State: "unknown", Message: "已触发签到，但流水暂不可读"}, err
	}
	if pts, ok := hasDailyGrantToday(bills, time.Now()); ok {
		msg := fmt.Sprintf("今日每日积分已领取 +%g", pts)
		if extra != "" {
			msg += "；" + extra
		}
		return provider.RewardResult{
			State:   "claimed",
			Message: msg,
			Credits: &pts,
		}, nil
	}

	msg := "今日每日积分尚未入账（上游通常在东八区 00:00 后分批发放，稍后自动复核）"
	if extra != "" {
		msg = extra + "；" + msg
	}
	return provider.RewardResult{
		State:   "claimable",
		Message: msg,
	}, nil
}

// PrepareInteractiveClaim checks daily_point_claim status and calls
// POST /api/web/points/v2/daily-claim/prepare to issue a claim_token along with
// the Aliyun Captcha V2 parameters for user-completed verification in the panel.
func (c *Client) PrepareInteractiveClaim(ctx context.Context, raw json.RawMessage) (provider.InteractiveClaimSession, error) {
	norm, _, err := c.Normalize(raw)
	if err != nil {
		return provider.InteractiveClaimSession{}, err
	}
	var cred Credentials
	if err := json.Unmarshal(norm, &cred); err != nil {
		return provider.InteractiveClaimSession{}, err
	}

	if settingData, serr := c.fetchSettingInfo(ctx, cred); serr == nil {
		if dpc := parseDailyPointClaim(settingData); dpc.Present {
			if dpc.Status == "claimed" {
				return provider.InteractiveClaimSession{
					AlreadyClaimed: true,
					Points:         dpc.Points,
					Message:        fmt.Sprintf("今日每日积分已领取 +%g", dpc.Points),
				}, nil
			}
			if dpc.Status != "claimable" {
				return provider.InteractiveClaimSession{}, fmt.Errorf("今日每日积分暂不可领取")
			}
		}
	}

	c.ensureTrustedDeviceIfNeeded(ctx, &cred)
	u := c.originBase() + PointsV2Prefix + DailyClaimPreparePath
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader([]byte("{}")))
	if err != nil {
		return provider.InteractiveClaimSession{}, err
	}
	req.Header.Set("Authorization", "Bearer "+cred.AccessToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.effectiveUA())
	c.applyDesktopHeaders(req.Header, ensureDeviceID(&cred))

	resp, err := egress.Do(c.HTTP, req)
	if err != nil {
		if ctx.Err() != nil {
			return provider.InteractiveClaimSession{}, ctx.Err()
		}
		return provider.InteractiveClaimSession{}, provider.NewTransportError(ProviderName, err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if resp.StatusCode == http.StatusUnauthorized {
		return provider.InteractiveClaimSession{}, &provider.Error{Status: 401, AccountFault: true, Message: "商汤小浣熊登录态已失效，请重新登录"}
	}

	var env struct {
		Code int `json:"code"`
		Data struct {
			ClaimToken   string  `json:"claim_token"`
			BusinessDate string  `json:"business_date"`
			Points       float64 `json:"points"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return provider.InteractiveClaimSession{}, providerhttp.Failure(ProviderName, resp.StatusCode)
		}
		return provider.InteractiveClaimSession{}, providerhttp.Broken(ProviderName)
	}
	if env.Code == 1000204 {
		return provider.InteractiveClaimSession{
			AlreadyClaimed: true,
			Points:         DailyGrantPerDay,
			Message:        "今日每日积分已领取",
		}, nil
	}
	if resp.StatusCode == http.StatusServiceUnavailable || env.Code == 1000208 {
		return provider.InteractiveClaimSession{}, fmt.Errorf("上游领取服务繁忙（业务码 %d），请稍后重试", env.Code)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || env.Code != 0 {
		if env.Code != 0 {
			return provider.InteractiveClaimSession{}, fmt.Errorf("准备每日积分领取失败（业务码 %d）", env.Code)
		}
		return provider.InteractiveClaimSession{}, providerhttp.Failure(ProviderName, resp.StatusCode)
	}
	token := strings.TrimSpace(env.Data.ClaimToken)
	if token == "" {
		return provider.InteractiveClaimSession{}, fmt.Errorf("上游未返回有效的领取令牌")
	}
	pts := env.Data.Points
	if pts <= 0 {
		pts = DailyGrantPerDay
	}
	return provider.InteractiveClaimSession{
		ClaimToken:   token,
		BusinessDate: strings.TrimSpace(env.Data.BusinessDate),
		Points:       pts,
		Message:      fmt.Sprintf("已准备今日 +%g 每日积分领取，请完成人机验证", pts),
		Captcha: provider.CaptchaConfig{
			Engine:   "aliyun",
			Protocol: "v2",
			Region:   AliyunCaptchaRegion,
			Prefix:   AliyunCaptchaPrefix,
			SceneID:  AliyunCaptchaSceneID,
		},
	}, nil
}

// SubmitInteractiveClaim submits the user-completed Aliyun Captcha V2 verify
// parameter together with claim_token to POST /api/web/points/v2/daily-claim.
func (c *Client) SubmitInteractiveClaim(ctx context.Context, raw json.RawMessage, claimToken, captchaParam string) (provider.InteractiveClaimOutcome, error) {
	claimToken = strings.TrimSpace(claimToken)
	captchaParam = strings.TrimSpace(captchaParam)
	if claimToken == "" {
		return provider.InteractiveClaimOutcome{}, invalid("缺少 claim_token")
	}
	if captchaParam == "" {
		return provider.InteractiveClaimOutcome{}, invalid("缺少人机验证参数 captcha_param")
	}
	norm, _, err := c.Normalize(raw)
	if err != nil {
		return provider.InteractiveClaimOutcome{}, err
	}
	var cred Credentials
	if err := json.Unmarshal(norm, &cred); err != nil {
		return provider.InteractiveClaimOutcome{}, err
	}

	payload, err := json.Marshal(map[string]string{
		"claim_token":   claimToken,
		"captcha_param": captchaParam,
	})
	if err != nil {
		return provider.InteractiveClaimOutcome{}, err
	}
	u := c.originBase() + PointsV2Prefix + DailyClaimPath
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(payload))
	if err != nil {
		return provider.InteractiveClaimOutcome{}, err
	}
	req.Header.Set("Authorization", "Bearer "+cred.AccessToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.effectiveUA())
	c.applyDesktopHeaders(req.Header, ensureDeviceID(&cred))

	resp, err := egress.Do(c.HTTP, req)
	if err != nil {
		if ctx.Err() != nil {
			return provider.InteractiveClaimOutcome{}, ctx.Err()
		}
		return provider.InteractiveClaimOutcome{}, provider.NewTransportError(ProviderName, err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if resp.StatusCode == http.StatusUnauthorized {
		return provider.InteractiveClaimOutcome{}, &provider.Error{Status: 401, AccountFault: true, Message: "商汤小浣熊登录态已失效，请重新登录"}
	}

	var env struct {
		Code int `json:"code"`
		Data struct {
			Status          string  `json:"status"`
			GrantedPoints   float64 `json:"granted_points"`
			AvailablePoints float64 `json:"available_points"`
			ExpireAt        string  `json:"expire_at"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return provider.InteractiveClaimOutcome{}, providerhttp.Failure(ProviderName, resp.StatusCode)
		}
		return provider.InteractiveClaimOutcome{}, providerhttp.Broken(ProviderName)
	}

	if resp.StatusCode >= 200 && resp.StatusCode < 300 && env.Code == 0 {
		_ = c.HeartbeatDevice(ctx, &cred)
		extra := c.claimExtraOnboarding(ctx, cred)
		pts := env.Data.GrantedPoints
		if pts <= 0 {
			pts = DailyGrantPerDay
		}
		msg := fmt.Sprintf("今日每日积分已领取 +%g", pts)
		if extra != "" {
			msg += "；" + extra
		}
		return provider.InteractiveClaimOutcome{
			Claimed:         true,
			GrantedPoints:   pts,
			AvailablePoints: env.Data.AvailablePoints,
			ExpireAt:        strings.TrimSpace(env.Data.ExpireAt),
			Message:         msg,
		}, nil
	}

	switch env.Code {
	case 1000204:
		return provider.InteractiveClaimOutcome{
			AlreadyClaimed: true,
			Code:           env.Code,
			Message:        "今日每日积分已领取",
		}, nil
	case 1000201, 1000202:
		return provider.InteractiveClaimOutcome{
			NeedCaptchaRetry: true,
			Code:             env.Code,
			Message:          "无痕校验未通过，请完成滑块人机验证",
		}, nil
	case 1000203, 1000207:
		return provider.InteractiveClaimOutcome{
			TokenExpired: true,
			Code:         env.Code,
			Message:      "领取令牌已过期，请重新准备后再试",
		}, nil
	case 1000208:
		return provider.InteractiveClaimOutcome{
			Busy:    true,
			Code:    env.Code,
			Message: "上游领取服务繁忙，请稍后重试",
		}, nil
	}
	if resp.StatusCode == http.StatusServiceUnavailable {
		return provider.InteractiveClaimOutcome{
			Busy:    true,
			Code:    env.Code,
			Message: "上游领取服务繁忙，请稍后重试",
		}, nil
	}
	if env.Code != 0 {
		return provider.InteractiveClaimOutcome{
			Code:    env.Code,
			Message: fmt.Sprintf("每日积分领取失败（业务码 %d）", env.Code),
		}, nil
	}
	return provider.InteractiveClaimOutcome{
		Message: fmt.Sprintf("每日积分领取失败（HTTP %d）", resp.StatusCode),
	}, nil
}

func (c *Client) claimExtraOnboarding(ctx context.Context, cred Credentials) string {
	var notes []string
	if c.claimOnboardingGrant(ctx, cred, DesktopGrantPath, DefaultClientPlatform, c.effectiveVersion()) {
		notes = append(notes, "已补领桌面端首登奖励 +3000")
	}
	if c.claimOnboardingGrant(ctx, cred, MobileGrantPath, "app-android", "v1.0.3") {
		notes = append(notes, "已补领移动端首登奖励 +3000")
	}
	return strings.Join(notes, "，")
}
