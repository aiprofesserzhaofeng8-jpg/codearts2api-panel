// Package jobs owns administrative task coordination, not platform protocols
// or the scheduler's atomic admission and ledger transactions.
package jobs

import (
	"codearts2api/internal/accounts"
	"codearts2api/internal/config"
	"codearts2api/internal/provider"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

type RewardStore interface {
	Accounts() []*accounts.Account
	Account(string) *accounts.Account
	Settings() config.Settings
	Save() error
	MarkClaimResult(string, string, bool, string)
	SaveDailyReward(string, string, string, string, bool, int64) error
}
type RewardOperations struct {
	Context       func(context.Context, *accounts.Account) context.Context
	Native        func(context.Context, *accounts.Account) (string, error)
	Provider      func(context.Context, *accounts.Account) (provider.Adapter, json.RawMessage, error)
	Registry      *provider.Registry
	DescribeError func(error) string
}
type Rewards struct {
	store            RewardStore
	locks            accounts.OperationLocks
	interactive      sync.Map // account ID -> *dailyTicket, serialized by the existing account lock
	invalidateCredit func(string)
	logf             func(string, ...any)
}

func NewRewards(store RewardStore, invalidateCredit func(string), logf func(string, ...any)) *Rewards {
	return &Rewards{store: store, invalidateCredit: invalidateCredit, logf: logf}
}

var rewardLocation = time.FixedZone("UTC+8", 8*60*60)

func DateFor(a *accounts.Account, now time.Time) string {
	if a.ProviderID() == provider.Qoder {
		// Qoder daily campaign windows turn over at 10:00 UTC+8.
		return now.In(rewardLocation).Add(-10 * time.Hour).Format("2006-01-02")
	}
	if a.ProviderID() != provider.CodeArts {
		return now.In(rewardLocation).Format("2006-01-02")
	}
	return now.Format("2006-01-02")
}
func Supported(a *accounts.Account, registry *provider.Registry) bool {
	if a.ProviderID() == provider.CodeArts {
		return true
	}
	if registry == nil {
		return false
	}
	adapter, ok := registry.Get(a.ProviderID())
	if !ok {
		return false
	}
	_, ok = adapter.(provider.DailyRewards)
	return ok
}

// A deferred reward is not a successful claim. Preserve its machine-readable
// state for the batch receipt without reporting a failed background operation.
type deferredReward struct{ state, message string }

func (d *deferredReward) Error() string { return d.message }

// A refresh or local expiry check may fail before the platform status call.
func expiredRaccoon(a *accounts.Account, err error) bool {
	var pe *provider.Error
	return a.ProviderID() == provider.Raccoon && errors.As(err, &pe) && pe.Status == 401
}

func reauthorizeReward() provider.RewardResult {
	return provider.RewardResult{State: "reauth_required", Message: "登录已失效，请重新授权小浣熊账号", RetryAfter: time.Now().Add(30 * time.Minute).Unix()}
}

func (s *Rewards) Status(ctx context.Context, a *accounts.Account, ops RewardOperations) (provider.RewardResult, error) {
	manualCheck := a.ProviderID() == provider.Raccoon
	if manualCheck {
		// Recheck under the claim lock, even during the automatic wait window.
		release, err := s.locks.Acquire(ctx, a.ID)
		if err != nil {
			return provider.RewardResult{}, err
		}
		defer release()
		a = s.store.Account(a.ID)
		if a == nil || !a.Enabled || a.ProviderID() != provider.Raccoon {
			return provider.RewardResult{}, fmt.Errorf("账号已删除、已停用或已变更")
		}
	}
	today := DateFor(a, time.Now())
	if a.LastClaimDate == today {
		return provider.RewardResult{State: "already_claimed", Message: "今日签到已在本网关确认"}, nil
	}
	if ops.Context != nil {
		ctx = ops.Context(ctx, a)
	}
	adapter, raw, err := ops.Provider(ctx, a)
	if expiredRaccoon(a, err) {
		return reauthorizeReward(), nil
	}
	if err != nil {
		return provider.RewardResult{}, err
	}
	rewards, ok := adapter.(provider.DailyRewards)
	if !ok {
		return provider.RewardResult{}, fmt.Errorf("此上游每日签到尚未接入")
	}
	result, err := rewards.DailyStatus(ctx, raw)
	changed := a.LastClaimState != result.State || a.NextClaimAt != result.RetryAfter
	if err == nil && (result.Confirmed() || (manualCheck && result.RetryAfter > 0 && changed)) {
		if saveErr := s.store.SaveDailyReward(a.ID, today, result.State, result.Message, result.Confirmed(), result.RetryAfter); saveErr != nil {
			if !result.Confirmed() {
				return result, fmt.Errorf("签到状态保存失败")
			}
			return result, fmt.Errorf("上游已确认签到，但本地状态保存失败")
		}
		if manualCheck && result.Confirmed() {
			s.invalidateCredit(a.ID)
		}
	}
	return result, err
}
func (s *Rewards) claimProviderDaily(ctx context.Context, a *accounts.Account, today string, ops RewardOperations) (string, error) {
	release, err := s.locks.Acquire(ctx, a.ID)
	if err != nil {
		return "", err
	}
	defer release()
	latest := s.store.Account(a.ID)
	if latest == nil {
		return "", fmt.Errorf("账号已删除")
	}
	if !latest.Enabled {
		return "", fmt.Errorf("账号已停用，请启用后再领取")
	}
	if latest.LastClaimDate == today {
		return "今日已确认签到，无需重复领取", nil
	}
	if latest.NextClaimAt > time.Now().Unix() {
		if latest.ProviderID() == provider.Raccoon {
			switch latest.LastClaimState {
			case "verification_required", "reauth_required", "unavailable":
				return latest.LastClaimMsg, &deferredReward{latest.LastClaimState, latest.LastClaimMsg}
			}
		}
		return "", fmt.Errorf("该账号签到暂处于等待期，请在 %s 后重试", time.Unix(latest.NextClaimAt, 0).In(rewardLocation).Format("15:04:05"))
	}
	if ops.Context != nil {
		ctx = ops.Context(ctx, latest)
	}
	adapter, raw, err := ops.Provider(ctx, latest)
	result := provider.RewardResult{}
	if expiredRaccoon(latest, err) {
		result, err = reauthorizeReward(), nil
	} else if err == nil {
		rewards, ok := adapter.(provider.DailyRewards)
		if !ok {
			return "", fmt.Errorf("此上游每日签到尚未接入")
		}
		result, err = rewards.ClaimDaily(ctx, raw)
	}
	state, message, next := "failed", "", time.Now().Add(30*time.Minute).Unix()
	confirmed := false
	if err != nil {
		message = err.Error()
	} else {
		state = result.State
		message = result.Message
		confirmed = result.Confirmed()
		if confirmed {
			next = 0
		} else if result.RetryAfter > 0 {
			next = result.RetryAfter
		}
	}
	if saveErr := s.store.SaveDailyReward(a.ID, today, state, message, confirmed, next); saveErr != nil {
		return message, fmt.Errorf("签到结果保存失败；请先核对上游状态，避免重复提交")
	}
	s.invalidateCredit(a.ID)
	if err != nil {
		return message, err
	}
	if !confirmed {
		if result.RetryAfter > 0 {
			return message, &deferredReward{state, message}
		}
		return message, fmt.Errorf("%s", message)
	}
	return message, nil
}
func (s *Rewards) RunDaily(ctx context.Context, ops RewardOperations) {
	st := s.store.Settings()
	if !st.AutoClaim {
		return
	}
	now := time.Now()
	if !WindowOpen(now, st.ClaimAfterHour, st.ClaimAfterMinute) {
		return
	}
	for _, a := range s.store.Accounts() {
		today := DateFor(a, now)
		if !Supported(a, ops.Registry) || !a.Enabled || a.LastClaimDate == today || a.NextClaimAt > now.Unix() {
			continue
		}
		if _, err := s.Claim(ctx, a, today, ops); err != nil {
			if _, deferred := err.(*deferredReward); deferred {
				continue
			}
			s.logf("账号 %s 自动领取活动福利失败: %s", a.DisplayName(), ops.DescribeError(err))
		}
	}
}

// WindowOpen 报告当前是否已过每日领取时刻。
func WindowOpen(now time.Time, hour, minute int) bool {
	cur := now.Hour()*60 + now.Minute()
	return cur >= hour*60+minute
}

// Claim reports persistence separately from irreversible upstream reward effects.
// CodeArts has no new deduplication lock or retry gate introduced here.
func (s *Rewards) Claim(ctx context.Context, a *accounts.Account, today string, ops RewardOperations) (string, error) {
	if a.ProviderID() != provider.CodeArts {
		return s.claimProviderDaily(ctx, a, DateFor(a, time.Now()), ops)
	}
	if today == "" {
		today = time.Now().Format("2006-01-02")
	}
	msg, err := ops.Native(ctx, a)
	record := msg
	if record == "" && err != nil {
		record = err.Error()
	}
	s.store.MarkClaimResult(a.ID, today, err == nil, record)
	if saveErr := s.store.Save(); saveErr != nil {
		if s.logf != nil {
			s.logf("保存状态文件失败: %v", saveErr)
		}
		return msg, fmt.Errorf("领取操作已执行，但结果未保存；请先核对上游状态，避免重复提交")
	}
	return msg, err
}

// Batch preserves sequential manual claims with one 60s context per account.
// Explicit requests retain their original provider/enablement handling.
func (s *Rewards) Batch(ctx context.Context, targets []*accounts.Account, explicit bool, today string, ops RewardOperations) ([]map[string]any, int) {
	if !explicit {
		targets = batchTargets(targets, ops)
	}
	return s.batch(ctx, targets, today, ops, nil)
}

func batchTargets(all []*accounts.Account, ops RewardOperations) []*accounts.Account {
	targets := make([]*accounts.Account, 0, len(all))
	for _, a := range all {
		if a.Enabled && Supported(a, ops.Registry) {
			targets = append(targets, a)
		}
	}
	return targets
}

func (s *Rewards) batch(ctx context.Context, targets []*accounts.Account, today string, ops RewardOperations, progress func([]map[string]any, int)) ([]map[string]any, int) {
	results := make([]map[string]any, 0, len(targets))
	okCount := 0
	for _, a := range targets {
		row := map[string]any{"id": a.ID, "name": a.DisplayName(), "provider": a.ProviderID()}
		if progress != nil && ctx.Err() != nil {
			// Never call Claim (including its persistence hooks) for unstarted work.
			row["ok"], row["message"] = false, "已取消"
		} else {
			attempt, cancel := context.WithTimeout(ctx, 60*time.Second)
			msg, err := s.Claim(attempt, a, today, ops)
			cancel()
			row["ok"] = err == nil
			if d, deferred := err.(*deferredReward); deferred {
				row["state"], row["message"] = d.state, d.message
			} else if err != nil {
				row["message"] = ops.DescribeError(err)
			} else {
				row["message"] = msg
				okCount++
			}
		}
		results = append(results, row)
		if progress != nil {
			progress(results[:len(results):len(results)], okCount)
		}
	}
	return results, okCount
}
