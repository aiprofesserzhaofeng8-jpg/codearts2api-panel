package raccoon

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"codearts2api/internal/provider"
	"codearts2api/internal/providerhttp"
)

const (
	ProviderID   = "raccoon"
	ProviderName = "商汤小浣熊"

	DefaultOrigin         = "https://xiaohuanxiong.com"
	AuthPrefix            = "/api/web/auth/v1"
	ElectronAuthPref      = "/api/electron/auth/v1"
	LLMPrefix             = "/api/web/llm/v2"
	PointsV1Prefix        = "/api/web/points/v1"
	PointsV2Prefix        = "/api/web/points/v2"
	OfficeV3Prefix        = "/api/web/office/v3"
	DesktopGrantPath      = "/api/web/desktop/v1/login/points/grant"
	MobileGrantPath       = "/api/web/mobile/v1/login/points/grant"
	AuthorizePath         = "/code/authorize"
	LoginCodePath         = "/login_with_authorization_code"
	RefreshPath           = "/refresh"
	UserInfoPath          = "/user_info"
	DeviceBindPath        = "/devices_current_bind"
	DeviceHBPath          = "/devices_current_heartbeat"
	CatalogPath           = "/model_catalog"
	ChatPath              = "/chat/completions"
	BalancePath           = "/balance"
	BillsPath             = "/bills"
	SettingInfoPath       = "/setting_info"
	DailyClaimPreparePath = "/daily-claim/prepare"
	DailyClaimPath        = "/daily-claim"

	AliyunCaptchaRegion  = "cn"
	AliyunCaptchaPrefix  = "hk1r5l"
	AliyunCaptchaSceneID = "1pkmy0x3"

	DefaultClientName     = "@raccoon/office-desktop"
	DefaultClientPlatform = "desktop-windows-x64"
	DefaultClientVersion  = "v1.1.5"
	DefaultClientChannel  = "official"
	DefaultUserAgent      = "Raccoon Work/1.1.5 (Windows)"

	LoginTTL             = 10 * time.Minute
	RestrictedCooldown   = 3 * time.Hour
	LimiterRetryWait     = 2 * time.Second
	DailyGrantPerDay     = 300
	DailyPoolFallbackCap = 2100
)

// Credentials is the canonical persisted credential shape for a Raccoon account.
type Credentials struct {
	AccessToken    string `json:"access_token"`
	RefreshToken   string `json:"refresh_token,omitempty"`
	ExpiresAtUnix  int64  `json:"expires_at_unix,omitempty"`
	UID            string `json:"uid,omitempty"`
	AccountID      string `json:"account_id,omitempty"`
	Name           string `json:"name,omitempty"`
	Phone          string `json:"phone,omitempty"`
	ClientDeviceID string `json:"client_device_id,omitempty"`
	DeviceID       string `json:"device_id,omitempty"`
	Source         string `json:"source,omitempty"`
}

type Client struct {
	HTTP          *http.Client
	Origin        string
	ClientVersion string
	UserAgent     string

	loginMu sync.Mutex
	logins  map[string]*loginSession
}

func New() *Client {
	return &Client{
		HTTP:          providerhttp.New(),
		Origin:        DefaultOrigin,
		ClientVersion: DefaultClientVersion,
		UserAgent:     DefaultUserAgent,
		logins:        make(map[string]*loginSession),
	}
}

func (c *Client) Describe() provider.Descriptor {
	return provider.Descriptor{
		ID:        ProviderID,
		Name:      ProviderName,
		Available: true,
		Login:     true,
		Scopes:    []string{"cn"},
	}
}

func (c *Client) originBase() string {
	base := strings.TrimRight(strings.TrimSpace(c.Origin), "/")
	if base == "" {
		return DefaultOrigin
	}
	return base
}

func (c *Client) effectiveVersion() string {
	v := strings.TrimSpace(c.ClientVersion)
	if v == "" {
		return DefaultClientVersion
	}
	return v
}

func (c *Client) effectiveUA() string {
	ua := strings.TrimSpace(c.UserAgent)
	if ua == "" {
		return DefaultUserAgent
	}
	return ua
}

func (c *Client) applyDesktopHeaders(h http.Header, deviceID string) {
	h.Set("x-client-name", DefaultClientName)
	h.Set("x-client-platform", DefaultClientPlatform)
	h.Set("x-client-version", c.effectiveVersion())
	h.Set("x-client-channel", DefaultClientChannel)
	h.Set("X-Raccoon-Language", "zh")
	if deviceID != "" {
		h.Set("x-client-device-id", deviceID)
	}
}

var (
	_ provider.Adapter                 = (*Client)(nil)
	_ provider.Streaming               = (*Client)(nil)
	_ provider.BrowserLogin            = (*Client)(nil)
	_ provider.CallbackLogin           = (*Client)(nil)
	_ provider.LoginReleaser           = (*Client)(nil)
	_ provider.DailyRewards            = (*Client)(nil)
	_ provider.InteractiveDailyRewards = (*Client)(nil)
)
