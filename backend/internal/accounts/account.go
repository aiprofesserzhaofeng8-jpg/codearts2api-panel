// Package accounts owns platform-neutral account metadata and credential lifecycle errors.
package accounts

import (
	"codearts2api/internal/config"
	"encoding/json"
	"errors"
)

// ErrAccountExists requires explicit confirmation before replacing an account.
var ErrAccountExists = errors.New("该账号已存在，请确认更新已有账号")

// ErrCredentialChanged rejects stale credential commits, including deleted accounts.
var ErrCredentialChanged = errors.New("账号凭据已更新或账号已删除，请重新发起请求")

// Account owns shared account metadata; platform credentials remain opaque.
type Account struct {
	ProxyFallbackOrigin string              `json:"proxy_fallback_origin_id,omitempty"`
	ProxyID             string              `json:"proxy_id,omitempty"`
	Egress              *config.EgressProxy `json:"-"`
	// Incarnation identifies a stored account across credential renewals in this process.
	Incarnation *byte           `json:"-"`
	Provider    string          `json:"provider,omitempty"`
	Scope       string          `json:"scope,omitempty"`
	ExternalID  string          `json:"external_id,omitempty"`
	Credentials json.RawMessage `json:"provider_credentials,omitempty"`

	// Optional scheduling hint, independent of credentials and access grants.
	RoutePreference config.RoutePreference `json:"route_preference,omitzero"`

	ID             string `json:"id"`
	Name           string `json:"name"`
	Source         string `json:"source"`    // desktop | manual
	UserData       string `json:"user_data"` // %APPDATA%\codearts-agent
	Enabled        bool   `json:"enabled"`
	Paused         bool   `json:"paused"`
	MaxInFlight    int    `json:"max_in_flight,omitempty"` // 0 inherits the pool default.
	CooldownUntil  int64  `json:"cooldown_until,omitempty"`
	CooldownReason string `json:"cooldown_reason,omitempty"`
	Status         string `json:"status"`
	Failures       int    `json:"failures"`
	LastErr        string `json:"last_err,omitempty"`
	LastUsed       int64  `json:"last_used"`
	Note           string `json:"note,omitempty"`
	// 每日运营活动福利的领取记录（按本地日期去重）
	LastClaimState string `json:"last_claim_state,omitempty"`
	NextClaimAt    int64  `json:"next_claim_at,omitempty"`
	LastClaimDate  string `json:"last_claim_date,omitempty"`
	LastClaimAt    int64  `json:"last_claim_at,omitempty"`
	LastClaimErr   string `json:"last_claim_err,omitempty"`
	LastClaimMsg   string `json:"last_claim_msg,omitempty"`
	// NativeCredential is an opaque immutable platform generation. The storage
	// codec retains schema 6's session key; new platforms use Credentials.
	// Only its owning adapter and codec interpret this value, never admission.
	NativeCredential any `json:"session,omitempty"`
}

// DisplayName 返回账号展示名。
func (a *Account) DisplayName() string {
	if a.Name != "" {
		return a.Name
	}
	if len(a.ID) > 8 {
		return a.ID[:8]
	}
	return a.ID
}

// ProviderID preserves old state files: omitted provider means CodeArts.
func (a *Account) ProviderID() string {
	if a.Provider == "" {
		return "codearts"
	}
	return a.Provider
}
