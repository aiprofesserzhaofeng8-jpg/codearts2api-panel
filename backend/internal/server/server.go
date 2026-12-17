// Package server 暴露 OpenAI 兼容的 HTTP 接口。
package server

import (
	"codearts2api/internal/egress"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"codearts2api/internal/access"
	"codearts2api/internal/accounts"
	"codearts2api/internal/apierr"
	"codearts2api/internal/catalog"
	"codearts2api/internal/codearts"
	"codearts2api/internal/config"
	"codearts2api/internal/gateway"
	"codearts2api/internal/jobs"
	"codearts2api/internal/provider"
	"codearts2api/internal/ratelimit"
	"codearts2api/internal/registry"
	"codearts2api/internal/releaseinfo"
	"codearts2api/internal/storage"
	codeartsup "codearts2api/internal/upstream/codearts"
	"codearts2api/internal/usage"
	"codearts2api/internal/websearch"
)

// Server 是网关 HTTP 服务。
type Server struct {
	Logger              *slog.Logger
	Egress              *egress.Pool
	proxyTests          proxyTestResults
	modelSyncLocks      accounts.OperationLocks
	modelPreviews       sync.Map // account ID -> *modelPreview
	UnifiedModels       *catalog.Management
	ReleaseInfo         *releaseinfo.Checker
	Admission           *gateway.Admission
	Credits             *accounts.Credits
	Welfare             *jobs.Welfare
	Rewards             *jobs.Rewards
	claimJobs           *jobs.ClaimJobs
	Catalog             *catalog.Runtime
	Configuration       *config.Management
	AccessManagement    *access.Management
	AccountProbes       *accounts.Probes
	ModelPolicies       *config.ModelPolicies
	Routing             *catalog.Routing
	AccountManagement   *accounts.Management
	BrowserLogins       *accounts.BrowserLogins
	Search              *websearch.Client
	Growth              *jobs.Growth
	Providers           *provider.Registry
	ProviderCredentials *accounts.ProviderCredentials
	ProviderLogins      *accounts.ProviderLogins
	Identity            *access.Identity
	consumerFailures    adminAttempts
	Users               *access.Users
	loginFailures       adminAttempts
	Pricing             *usage.Management
	responsesReasoning  responsesReasoningCache
	Store               *storage.Store
	CodeArts            *codeartsup.Adapter
	Completions         *gateway.Completions
	Up                  *codearts.Client
	Cred                *codearts.Manager
	Reg                 *registry.Registry
	Logins              *codearts.LoginManager
	// Limits 是按 API 密钥的自我保护限流（QPS + 在飞并发）。
	Limits *ratelimit.Limiter
}

// Dependencies contains upstream services assembled by internal/app.
type Dependencies struct {
	Logger              *slog.Logger
	Egress              *egress.Pool
	UnifiedModels       *catalog.Management
	Identity            *access.Identity
	Users               *access.Users
	Admission           *gateway.Admission
	Pricing             *usage.Management
	Growth              *jobs.Growth
	Credits             *accounts.Credits
	Welfare             *jobs.Welfare
	Rewards             *jobs.Rewards
	Catalog             *catalog.Runtime
	Configuration       *config.Management
	AccessManagement    *access.Management
	AccountProbes       *accounts.Probes
	ModelPolicies       *config.ModelPolicies
	Routing             *catalog.Routing
	AccountManagement   *accounts.Management
	BrowserLogins       *accounts.BrowserLogins
	ProviderLogins      *accounts.ProviderLogins
	ProviderCredentials *accounts.ProviderCredentials
	CodeArts            *codeartsup.Adapter
	Completions         *gateway.Completions
	Up                  *codearts.Client
	Cred                *codearts.Manager
	Logins              *codearts.LoginManager
	Providers           *provider.Registry
	Reg                 *registry.Registry
	Search              *websearch.Client
}

// New constructs HTTP runtime state using the supplied application services.
func New(st *storage.Store, deps Dependencies) *Server {
	s := &Server{Logger: deps.Logger, Egress: deps.Egress, Admission: deps.Admission, Pricing: deps.Pricing, Welfare: deps.Welfare, Growth: deps.Growth, Credits: deps.Credits, Rewards: deps.Rewards, Catalog: deps.Catalog, Configuration: deps.Configuration, AccessManagement: deps.AccessManagement, AccountManagement: deps.AccountManagement, AccountProbes: deps.AccountProbes, ModelPolicies: deps.ModelPolicies, Routing: deps.Routing, BrowserLogins: deps.BrowserLogins, ProviderLogins: deps.ProviderLogins, ProviderCredentials: deps.ProviderCredentials, Store: st, Up: deps.Up, Cred: deps.Cred, Logins: deps.Logins,
		Users: deps.Users, Identity: deps.Identity, UnifiedModels: deps.UnifiedModels,
		CodeArts: deps.CodeArts, Completions: deps.Completions,
		Providers: deps.Providers, Reg: deps.Reg, Search: deps.Search}
	if s.ProviderCredentials != nil {
		s.ProviderCredentials.RefreshFailed = s.credentialRefreshFailed
	}
	if s.Cred != nil {
		s.Cred.RefreshFailed = s.credentialRefreshFailed
	}
	s.Limits = ratelimit.New(rateLimitConfig(st.Settings()), nil)
	return s
}

// Handler 返回完整路由。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/setup/status", installedSetupStatus)
	mux.HandleFunc("/setup/install", closedSetupInstall)
	mux.HandleFunc("/setup", serveConsole)
	mux.HandleFunc("/admin/api/users", s.withAdminAuth(s.handleAdminUsers))
	s.registerConsumerRoutes(mux)
	mux.HandleFunc("/auth/callback", serveRaccoonCallback)
	mux.HandleFunc("/auth/login", s.handleLogin)
	mux.HandleFunc("/auth/logout", s.handleLogout)
	mux.HandleFunc("/auth/session", s.handleSession)
	mux.HandleFunc("/user/api/profile", s.withUserAuth(s.handleUserProfile))
	mux.HandleFunc("/user/api/password", s.withUserAuth(s.handleUserPassword))
	mux.HandleFunc("/user/api/keys", s.withUserAuth(s.handleUserKeys))
	mux.HandleFunc("/user/api/keys/reveal", s.withUserAuth(s.handleUserKeyReveal))
	mux.HandleFunc("/user/api/keys/models", s.withUserAuth(s.keyUseModels(false)))
	mux.HandleFunc("/user/api/usage", s.withUserAuth(s.handleUserUsage))
	mux.HandleFunc("/user/api/models", s.withUserAuth(s.handleUserModels))
	mux.HandleFunc("/user", serveConsole)
	mux.HandleFunc("/login", serveConsole)
	mux.HandleFunc("/admin/api/providers", s.withAdminAuth(s.handleProviders))
	mux.HandleFunc("/admin/api/provider-login", s.withAdminAuth(s.handleProviderLogin))
	mux.HandleFunc("/admin/api/provider-import", s.withAdminAuth(s.handleProviderImport))
	mux.HandleFunc("/admin/api/trae-device", s.withAdminAuth(s.handleTraeDevice))
	mux.HandleFunc("/admin/api/audit", s.withAdminAuth(s.handleAudit))

	// 探活
	mux.HandleFunc("/ping", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("pong"))
	})
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/healthz", s.handleHealth)

	// 推理（鉴权在前，限流在后：限流器只看到已通过鉴权的密钥）
	mux.HandleFunc("/v1/capabilities", s.withAuth(s.handleCapabilities))
	mux.HandleFunc("/v1/responses/", s.withAuth(unsupportedCapability))
	mux.HandleFunc("/responses/", s.withAuth(unsupportedCapability))
	mux.HandleFunc("/v1/client-profile", s.withAuth(s.withRateLimit(errOpenAI, s.handleClientProfile)))
	mux.HandleFunc("/v1/models", s.withAuth(s.withRateLimit(errOpenAI, s.handleModels)))
	mux.HandleFunc("/v1/chat/completions", s.withAuth(s.withRateLimit(errOpenAI, s.withKeyBudget(errOpenAI, s.handleChatCompletions))))
	mux.HandleFunc("/v1/systemone", s.withAuth(s.withRateLimit(errOpenAI, s.withKeyBudget(errOpenAI, s.handleSystemOne))))
	mux.HandleFunc("/v1/responses", s.withAuth(s.withRateLimit(errOpenAI, s.withKeyBudget(errOpenAI, s.handleResponses))))
	mux.HandleFunc("/responses", s.withAuth(s.withRateLimit(errOpenAI, s.withKeyBudget(errOpenAI, s.handleResponses))))
	for _, path := range []string{"/v1/alpha/search", "/alpha/search", "/backend-api/codex/alpha/search"} {
		mux.HandleFunc(path, s.withAuth(s.withRateLimit(errOpenAI, s.handleAlphaSearch)))
	}
	mux.HandleFunc("/v1/search", s.withAuth(s.withRateLimit(errOpenAI, s.handleExternalSearch)))
	mux.HandleFunc("/v1/search/messages", s.withAuthStyle(errAnthropic, s.withRateLimit(errAnthropic, s.withKeyBudget(errAnthropic, s.handleSearchMessages))))
	for _, name := range []string{provider.CodeArts, provider.WorkBuddy, provider.Trae, provider.TeleAgent, provider.MobileClaw} {
		mux.HandleFunc("/v1/search/"+name+"/messages", s.withAuthStyle(errAnthropic, s.withRateLimit(errAnthropic, s.withKeyBudget(errAnthropic, s.searchForProvider(name)))))
	}
	mux.HandleFunc("/v1/messages", s.withAuthStyle(errAnthropic, s.withRateLimit(errAnthropic, s.handleMessagesEndpoint)))

	// 控制台 API（统一走管理鉴权 + 同源校验）
	mux.HandleFunc("/admin/api/model-policies", s.withAdminAuth(s.handleAdminModelPolicies))
	mux.HandleFunc("/admin/api/model-defaults", s.withAdminAuth(s.handleDefaultModels))
	mux.HandleFunc("/admin/api/unified-models", s.withAdminAuth(s.handleUnifiedModels))
	mux.HandleFunc("/admin/api/unified-models/", s.withAdminAuth(s.handleUnifiedModels))
	mux.HandleFunc("/admin/api/state", s.withAdminAuth(s.handleAdminState))
	mux.HandleFunc("/admin/api/accounts", s.withAdminAuth(s.handleAdminAccounts))
	mux.HandleFunc("/admin/api/keys/budget", s.withAdminAuth(s.handleKeyBudget))
	mux.HandleFunc("/admin/api/groups/presets", s.withAdminAuth(s.handleMappingPresets))
	mux.HandleFunc(proxiesPath, s.withAdminAuth(s.handleProxies))
	mux.HandleFunc(proxiesPath+"/", s.withAdminAuth(s.handleProxies))
	mux.HandleFunc(searchServicesPath, s.withAdminAuth(s.handleSearchServices))
	mux.HandleFunc(searchServicesPath+"/", s.withAdminAuth(s.handleSearchServices))
	mux.HandleFunc("/admin/api/groups", s.withAdminAuth(s.handleAdminGroups))
	mux.HandleFunc("/admin/api/keys/group", s.withAdminAuth(s.handleKeyGroup))
	mux.HandleFunc("/admin/api/keys/reveal", s.withAdminAuth(s.handleAdminKeyReveal))
	mux.HandleFunc("/admin/api/keys/models", s.withAdminAuth(s.keyUseModels(true)))
	mux.HandleFunc("/admin/api/keys", s.withAdminAuth(s.handleAdminKeys))
	mux.HandleFunc("/admin/api/logs/health", s.withAdminAuth(s.handlePassiveHealth))
	mux.HandleFunc("/admin/api/logs", s.withAdminAuth(s.handleAdminLogs))
	mux.HandleFunc("/admin/api/usage", s.withAdminAuth(s.handleAdminUsage))
	mux.HandleFunc("/admin/api/pricing", s.withAdminAuth(s.handleAdminPricing))
	mux.HandleFunc("/admin/api/pricing/default", s.withAdminAuth(s.handleAdminDefaultPricing))
	mux.HandleFunc("/admin/api/stats", s.withAdminAuth(s.handleAdminStats))
	mux.HandleFunc("/admin/api/version/rollback-versions", s.withAdminAuth(s.handleRollbackVersions))
	mux.HandleFunc("/admin/api/version/rollback", s.withAdminAuth(s.handleMaintenance))
	mux.HandleFunc("/admin/api/version/update", s.withAdminAuth(s.handleMaintenance))
	mux.HandleFunc("/admin/api/version/restart", s.withAdminAuth(s.handleMaintenance))
	mux.HandleFunc("/admin/api/version", s.withAdminAuth(s.handleVersion))
	mux.HandleFunc("/admin/api/prompts", s.withAdminAuth(s.handlePrompts))
	mux.HandleFunc("/admin/api/prompts/preview", s.withAdminAuth(s.handlePromptPreview))
	mux.HandleFunc("/admin/api/settings", s.withAdminAuth(s.handleAdminSettings))
	mux.HandleFunc("/admin/api/checkin", s.withAdminAuth(s.handleAdminCheckin))
	mux.HandleFunc("/admin/api/credits", s.withAdminAuth(s.handleAdminCredits))
	mux.HandleFunc("/admin/api/models/probe", s.withAdminAuth(s.handleAdminModelProbe))
	mux.HandleFunc("/admin/api/models/refresh", s.withAdminAuth(s.handleAdminRefreshModels))
	mux.HandleFunc("/admin/api/accounts/channel", s.withAdminAuth(s.handleChannel))
	mux.HandleFunc("/admin/api/channels", s.withAdminAuth(s.handleChannels))
	mux.HandleFunc("/admin/api/channels/preview", s.withAdminAuth(s.handleChannelPreview))
	mux.HandleFunc("/admin/api/channels/routing", s.withAdminAuth(s.handleChannelRouting))
	mux.HandleFunc("/admin/api/channels/test", s.withAdminAuth(s.handleChannelTest))
	mux.HandleFunc("/admin/api/accounts/models", s.withAdminAuth(s.handleAccountModels))
	mux.HandleFunc("/admin/api/claim", s.withAdminAuth(s.handleAdminClaim))
	mux.HandleFunc("/admin/api/claim/job", s.withAdminAuth(s.handleAdminClaimJob))
	mux.HandleFunc("/admin/api/claim/verify", s.withAdminAuth(s.handleClaimVerification))
	mux.HandleFunc("/admin/claim-window", s.withAdminAuth(serveClaimWindow))
	mux.HandleFunc("/claim-challenge", serveClaimChallenge)
	mux.HandleFunc("/admin/api/welfare", s.withAdminAuth(s.handleAdminWelfare))
	mux.HandleFunc("/admin/api/workbuddy/tasks", s.withAdminAuth(s.handleGrowthTasks))
	mux.HandleFunc("/admin/api/workbuddy/tasks/claim", s.withAdminAuth(s.handleGrowthClaim))
	mux.HandleFunc("/admin/api/workbuddy/tasks/accept", s.withAdminAuth(s.handleGrowthAccept))
	mux.HandleFunc("/admin/api/workbuddy/tasks/run", s.withAdminAuth(s.handleGrowthRun))
	mux.HandleFunc("/admin/api/invite", s.withAdminAuth(s.handleAdminInvite))
	mux.HandleFunc("/admin/api/login/start", s.withAdminAuth(s.handleAdminLoginStart))
	mux.HandleFunc("/admin/api/login/poll", s.withAdminAuth(s.handleAdminLoginPoll))
	mux.HandleFunc("/admin/api/login/complete", s.withAdminAuth(s.handleAdminLoginComplete))
	mux.HandleFunc("/admin/api/login/callback", s.withAdminAuth(s.handleAdminLoginCallback))
	mux.HandleFunc("/admin/api/login/cancel", s.withAdminAuth(s.handleAdminLoginCancel))

	// 运行指标（Prometheus 文本格式，与管理接口同一套鉴权）
	mux.HandleFunc("/metrics", s.withAdminAuth(s.handleMetrics))

	// 控制台静态资源（内嵌，同源）
	mux.HandleFunc("/assets/", serveConsoleAsset)
	mux.HandleFunc("/theme.js", serveConsoleAsset)
	mux.HandleFunc("/favicon.svg", serveConsoleAsset)
	mux.HandleFunc("/favicon.ico", serveConsoleAsset)

	mux.HandleFunc("/", s.handleRoot)

	return s.withCORS(mux)
}

// withCORS 处理跨域。
//
// 默认只放行**同源**请求（即控制台自己的页面）；需要别的来源时在设置里
// 显式列出（逗号分隔）。不提供通配符。
func (s *Server) withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		allowed := s.corsOrigin(r)
		writeCORSHeaders(w, allowed)
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// writeCORSHeaders 仅在来源通过校验时写入跨域响应头。
func writeCORSHeaders(w http.ResponseWriter, allowed string) {
	if allowed == "" || hasWildcard(allowed) {
		return
	}
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", allowed)
	h.Set("Vary", "Origin")
	h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, x-api-key, anthropic-version, x-session-id, X-CodeArts-Request-Kind")
	h.Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
}

// corsOrigin 返回应当回给浏览器的 Allow-Origin 值，空串表示不放行。
//
// 默认只放行**同源**：以前默认放行 localhost / 127.0.0.1 / [::1] 的任意端口，
// 等于让本机随便一个 Web 服务都能读到 /admin/api/* 的响应（含导出登录态）。
// 需要跨来源时在设置里显式列出。
func (s *Server) corsOrigin(r *http.Request) string {
	raw := r.Header.Get("Origin")
	if raw == "" || raw == "null" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	if cfg := strings.TrimSpace(s.Store.Settings().CORSOrigin); cfg != "" {
		for _, entry := range strings.Split(cfg, ",") {
			entry = strings.TrimSpace(entry)
			if entry != "" && !hasWildcard(entry) && strings.EqualFold(entry, raw) {
				return entry
			}
		}
		return ""
	}
	// 同源（浏览器对同源 POST 也会带 Origin）：回显即可
	if strings.EqualFold(u.Host, r.Host) {
		return raw
	}
	return ""
}

// hasWildcard 报告字符串是否含通配符字符。
func hasWildcard(s string) bool { return strings.IndexByte(s, '*') >= 0 }

// isLoopbackHost 判断主机名是否为本机环回地址。
func isLoopbackHost(host string) bool {
	switch strings.ToLower(host) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

// IsLoopbackHost 供启动时判断监听范围（是否只监听本机）。
func IsLoopbackHost(host string) bool { return isLoopbackHost(host) }

func (s *Server) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return s.withAuthStyle(errOpenAI, next)
}
func (s *Server) withAuthStyle(style errStyle, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		reject := func(message string) {
			if style == errAnthropic {
				writeAnthropicErr(w, 401, "authentication_error", message)
			} else {
				writeErr(w, 401, message, "invalid_request_error")
			}
		}
		key := extractKey(r)
		if key == "" {
			reject("缺少 API 密钥")
			return
		}
		userID, groupID, err := s.Store.AuthenticateKeyIdentity(key)
		if err == access.ErrGroupUnavailable {
			if style == errAnthropic {
				writeAnthropicErr(w, 403, "permission_error", err.Error(), "group_unavailable")
			} else {
				writeErr(w, 403, err.Error(), "permission_error", "group_unavailable")
			}
			return
		}
		if err != nil {
			reject("API 密钥无效或已停用")
			return
		}
		ctx := context.WithValue(r.Context(), groupKeyContext{}, key)
		ctx = context.WithValue(ctx, inferenceGroupKey{}, groupID)
		if userID != "" {
			ctx = context.WithValue(ctx, inferenceUserKey{}, userID)
		}
		next(w, r.WithContext(ctx))
	}
}

// errStyle 决定错误响应用哪套协议的结构。
//
// 两套协议的 HTTP 状态码与语义一致，但错误体的 JSON 形状不同：
// OpenAI 是 {"error":{...}}，Anthropic 是 {"type":"error","error":{...}}。
type errStyle int

const (
	errOpenAI errStyle = iota
	errAnthropic
)

// anonymousLimitKey 是未签发密钥时所有匿名调用共用的限流桶。
const anonymousLimitKey = "\x00anonymous"

// withRateLimit 按 API 密钥做自我保护限流（QPS + 在飞并发）。
//
// 必须挂在 withAuth **之后**：限流器只看到已通过鉴权的密钥，桶的数量因此被
// 已签发密钥数封顶，不需要回收；未签发密钥时所有匿名调用共用一个桶。
//
// 拒绝发生在调用上游之前 —— 被限流的请求不消耗账号额度。
func (s *Server) withRateLimit(style errStyle, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := extractKey(r)
		if key == "" {
			key = anonymousLimitKey
		}
		release, retryAfter, ok := s.Limits.Acquire(key)
		if !ok {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfterSeconds(retryAfter)))
			writeAPIErr(w, style, &apierr.RateLimited{RetryAfter: retryAfter})
			return
		}
		defer release()
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		writer, finish := boundResponseConnection(w, cancel, 30*time.Second)
		defer finish()
		r = r.WithContext(ctx)
		if r.Body != nil {
			r.Body = &connectionBody{ReadCloser: r.Body, controller: http.NewResponseController(w), cancel: cancel, deadline: 30 * time.Second}
		}
		next(writer, r)
	}
}

// retryAfterSeconds 把等待时长转成 Retry-After 的秒数（向上取整、至少 1）。
func retryAfterSeconds(d time.Duration) int {
	secs := int(math.Ceil(d.Seconds()))
	if secs < 1 {
		secs = 1
	}
	return secs
}

// writeAPIErr 按指定协议风格写出错误。
//
// 状态码与两套 error.type 一律由 apierr.From 决定 —— 这里只选形状，不选语义。
func writeAPIErr(w http.ResponseWriter, style errStyle, err error) {
	e := apierr.From(err)
	if e.Status == http.StatusTooManyRequests || e.Status == http.StatusServiceUnavailable {
		var until int64
		var native *codearts.UpstreamError
		var hint *requestRetryDeadline
		var model *config.ModelError
		var upstream *provider.Error
		switch {
		case errors.As(err, &hint):
			until = hint.until
		case errors.As(err, &model):
			until = model.RetryAt
		case errors.As(err, &upstream):
			until = upstream.RetryAt
		case errors.As(err, &native):
			until = native.RetryAt
		}
		if remaining := until - time.Now().Unix(); remaining > 0 {
			w.Header().Set("Retry-After", strconv.FormatInt(remaining, 10))
		}
	}
	if style == errAnthropic {
		writeAnthropicErr(w, e.Status, e.Anthropic, err.Error(), apierr.Reason(err))
		return
	}
	writeErr(w, e.Status, err.Error(), e.OpenAI, apierr.Reason(err))
}

// rateLimitConfig 把设置转换为限流参数。
func rateLimitConfig(st storage.Settings) ratelimit.Config {
	return ratelimit.Config{
		Enabled:     st.RateLimitEnabled,
		QPS:         st.RateLimitQPS,
		Burst:       st.RateLimitBurst,
		Concurrency: st.RateLimitConcurrency,
	}
}

// ApplyRateLimit 把设置里的限流参数同步到限流器（热更新）。
func (s *Server) ApplyRateLimit() {
	if s.Limits != nil {
		s.Limits.SetConfig(rateLimitConfig(s.Store.Settings()))
	}
}

// withAdminAuth authorizes only server-issued administrator sessions. Neither
// passwords in headers, inference API keys nor loopback addresses grant a role.
func (s *Server) withAdminAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		u, ok := s.authenticatedPrincipal(r)
		if !ok {
			writeErr(w, 401, "请先登录", "authentication_error")
			return
		}
		if u.Role != access.RoleAdmin {
			writeErr(w, 403, "需要管理员权限", "permission_error")
			return
		}
		if !sessionSameOrigin(r) {
			writeErr(w, 403, "跨站管理请求被拒绝", "permission_error")
			return
		}
		s.serveAudited(w, r, "admin:"+u.ID, next)
	}
}

// secureEqual 以恒定时间比较两个字符串（先哈希，避免长度泄露）。
func secureEqual(a, b string) bool {
	ha := sha256.Sum256([]byte(a))
	hb := sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(ha[:], hb[:]) == 1
}

// adminSameOrigin 校验写操作来源：与请求 Host 同源，或命中显式 CORS 允许列表。
func (s *Server) adminSameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	if cfg := strings.TrimSpace(s.Store.Settings().CORSOrigin); cfg != "" {
		for _, entry := range strings.Split(cfg, ",") {
			entry = strings.TrimSpace(entry)
			if entry != "" && !hasWildcard(entry) && strings.EqualFold(entry, origin) {
				return true
			}
		}
	}
	return false
}

// persist 保存状态文件，失败时记日志。
//
// 控制台各操作遍布 Save 调用，逐一处理错误会淹没业务逻辑；但**绝不能静默忽略** ——
// 状态文件里含 STS 凭据与 refresh_token，写失败（磁盘满 / 文件被占用）
// 意味着签到记录、密钥、设置会悄悄丢失。
func (s *Server) persist() {
	if err := s.Store.Save(); err != nil {
		log.Printf("保存状态文件失败: %v", err)
	}
}

// resolveOptions 把设置转换为凭据解析策略。
func (s *Server) resolveOptions() codearts.ResolveOptions {
	st := s.Store.Settings()
	ttl := time.Duration(st.LiveTTLSeconds) * time.Second
	if ttl <= 0 {
		ttl = 10 * time.Second
	}
	return codearts.ResolveOptions{
		LiveTTL:      ttl,
		Margin:       5 * time.Minute,
		AllowRefresh: st.AutoRefresh,
		WriteBack:    st.WriteBackToIDE,
	}
}

// sanitizedSettings 返回可下发给前端的设置（管理密码不外泄）。
func sanitizedSettings(st storage.Settings) map[string]any {
	return map[string]any{
		"common_prompt":             st.CommonPrompt,
		"pool":                      st.Pool,
		"workbuddy":                 st.WorkBuddy,
		"codearts":                  st.CodeArts,
		"trae":                      st.Trae,
		"qoder":                     st.Qoder,
		"kiro":                      st.Kiro,
		"chatgpt":                   st.ChatGPT,
		"claude":                    st.Claude,
		"teleagent":                 st.TeleAgent,
		"mobileclaw":                st.MobileClaw,
		"model_aliases":             st.ModelAliases,
		"default_model":             st.DefaultModel,
		"force_model":               st.ForceModel,
		"request_timeout_unlimited": st.RequestTimeoutUnlimited,
		"stream_idle_timeout_sec":   st.StreamIdleTimeout,
		"stream_keepalive_sec":      st.StreamKeepalive,
		"request_timeout_sec":       st.RequestTimeout,
		"max_retries":               st.MaxRetries,
		"log_keep":                  st.LogKeep,
		"cors_origin":               st.CORSOrigin,
		"auto_refresh":              st.AutoRefresh,
		"allow_credit_models":       st.AllowCreditModels,
		"rate_limit_enabled":        st.RateLimitEnabled,
		"rate_limit_qps":            st.RateLimitQPS,
		"rate_limit_burst":          st.RateLimitBurst,
		"rate_limit_concurrency":    st.RateLimitConcurrency,
		"auto_claim":                st.AutoClaim,
		"claim_after_hour":          st.ClaimAfterHour,
		"claim_after_minute":        st.ClaimAfterMinute,
		"write_back_to_ide":         st.WriteBackToIDE,
		"live_ttl_sec":              st.LiveTTLSeconds,
		"user_data_dir":             st.UserDataDir,
		"login_port":                st.LoginPort,
		"plugin_name":               st.PluginName,
		"plugin_version":            st.PluginVersion,
		"ide_name":                  st.IDEName,
		"ide_version":               st.IDEVersion,
		"language":                  st.Language,
		"admin_password_set":        st.AdminPassword != "",
	}
}

func extractKey(r *http.Request) string {
	if h := r.Header.Get("Authorization"); h != "" {
		if v, ok := strings.CutPrefix(h, "Bearer "); ok {
			return strings.TrimSpace(v)
		}
		return strings.TrimSpace(h)
	}
	if v := r.Header.Get("x-api-key"); v != "" {
		return strings.TrimSpace(v)
	}
	return ""
}

// --- 基础端点 ---

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Panel-Instance", bootID)
	if s.ReleaseInfo != nil {
		w.Header().Set("X-Panel-Version", s.ReleaseInfo.Current)
	}
	accts := s.Store.Accounts()
	ok := 0
	for _, a := range s.Store.PoolSnapshot() {
		if a.State == "ready" {
			ok++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"service":  "codearts2api-panel",
		"status":   "ok",
		"accounts": len(accts),
		"ready":    ok,
		"models":   len(s.Reg.List(nil)),
	})
}

// handleRoot 返回控制台单页；其余未知路径返回 404。
func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		writeErr(w, http.StatusNotFound, "未找到该路径", "invalid_request_error")
		return
	}
	serveConsole(w, r)
}

// --- 工具函数 ---

func writeJSON(w http.ResponseWriter, code int, v any) {
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("写响应失败: %v", err)
	}
}

func writeErr(w http.ResponseWriter, code int, msg, typ string, reason ...string) {
	err := map[string]any{"message": msg, "type": typ, "code": code}
	if len(reason) > 0 && reason[0] != "" {
		err["reason"] = reason[0]
	}
	writeJSON(w, code, map[string]any{
		"error": err,
	})
}

// intQuery 读取整数查询参数。
func intQuery(r *http.Request, key string) int {
	n, _ := strconv.Atoi(r.URL.Query().Get(key))
	return n
}
