// Package apierr 把内部错误统一映射为对外 HTTP 语义。
//
// 网关对外暴露两套协议（OpenAI 与 Anthropic），同一个内部错误在两套协议里
// 需要不同的 error.type，但 HTTP 状态码是共通的。把三者的映射集中在一个
// 地方，避免 chat.go / anthropic.go 各维护一份表、改一处漏一处。
//
// 设计要点：映射是「内部错误 → 对外表述」的纯函数，不依赖任何 HTTP 上下文，
// 因此可以被单元测试完整覆盖。
package apierr

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/codearts"
	"codearts2api/internal/config"
	"codearts2api/internal/provider"
)

// Compatibility identities; canonical business errors live below HTTP mapping.
var NoAccount = accounts.ErrNoAccount

type ModelNotFound = provider.ModelNotFound

// RateLimited 表示**网关侧**的限流拦截。
//
// 必须与上游 429 区分开：上游 429 是「账号的并发会话满了，换个时机或换个账号再试」，
// 网关侧限流是「这个密钥自己打得太快」。两者对外状态码相同，但语义与退避时长不同 ——
// 这里的 RetryAfter 是网关能算准的，上游给不了。
type RateLimited struct {
	// RetryAfter 是建议客户端等待的时长，恒大于 0。
	RetryAfter time.Duration
}

// Error 实现 error。
func (e *RateLimited) Error() string {
	secs := int(math.Ceil(e.RetryAfter.Seconds()))
	if secs < 1 {
		secs = 1
	}
	return fmt.Sprintf("请求过于频繁：该密钥已触发网关限流，请在 %d 秒后重试", secs)
}

// Error 是一次失败的对外表述。
type Error struct {
	// Status 是对外的 HTTP 状态码。
	Status int
	// OpenAI 是 OpenAI 风格的 error.type。
	OpenAI string
	// Anthropic 是 Anthropic 风格的 error.type。
	Anthropic string
}

// Reason identifies gateway model errors without relabeling upstream failures.
func Reason(err error) string {
	var model *config.ModelError
	if errors.As(err, &model) {
		return model.Reason
	}
	var missing *provider.ModelNotFound
	if errors.As(err, &missing) {
		return "model_not_found"
	}
	return ""
}

// From 把内部错误映射为对外表述。
//
// 映射表（与 README「错误语义」一节一一对应）：
//
//	情况                        状态码  OpenAI type            Anthropic type
//	账号池为空                   503     server_error         overloaded_error
//	凭据失效（无法续期）          502     credentials_error    authentication_error
//	网关侧限流（本机密钥打太快）   429     rate_limit_error     rate_limit_error
//	上游并发上限 / 429           429     rate_limit_error     rate_limit_error
//	参数或模型名不合法            400     invalid_request_error invalid_request_error
//	模型不存在                   404     invalid_request_error invalid_request_error
//	上游 5xx / 网络错误           502     upstream_error       overloaded_error
//
// 「凭据失效」必须与上游临时故障区分开：前者重试没有意义，只能重新登录；
// 把它报成 overloaded_error 会让客户端一直退避重试。
func From(err error) Error {
	if err == nil {
		return Error{Status: http.StatusOK}
	}
	var timeout interface{ GatewayTimeout() bool }
	if errors.As(err, &timeout) && timeout.GatewayTimeout() {
		return Error{Status: 504, OpenAI: "upstream_error", Anthropic: "api_error"}
	}
	var model *config.ModelError
	if errors.As(err, &model) {
		kind := "invalid_request_error"
		anthropic := kind
		if model.Status >= 500 {
			kind = "server_error"
			anthropic = "api_error"
		}
		if model.Status == 403 {
			kind = "permission_error"
			anthropic = kind
		}
		if model.Status == 429 {
			return Error{Status: 429, OpenAI: "rate_limit_error", Anthropic: "rate_limit_error"}
		}
		if model.Status == 503 {
			kind = "server_error"
			anthropic = "overloaded_error"
		}
		return Error{Status: model.Status, OpenAI: kind, Anthropic: anthropic}
	}
	var unavailable interface{ ServiceUnavailable() bool }
	if errors.As(err, &unavailable) && unavailable.ServiceUnavailable() {
		return Error{Status: http.StatusServiceUnavailable, OpenAI: "server_error", Anthropic: "overloaded_error"}
	}
	var budget interface{ BudgetExceeded() bool }
	var concurrency interface{ ConcurrencyExceeded() bool }
	if errors.As(err, &concurrency) && concurrency.ConcurrencyExceeded() {
		return Error{Status: http.StatusTooManyRequests, OpenAI: "rate_limit_error", Anthropic: "rate_limit_error"}
	}
	if errors.As(err, &budget) && budget.BudgetExceeded() {
		return Error{Status: http.StatusPaymentRequired, OpenAI: "budget_exceeded", Anthropic: "permission_error"}
	}
	var upstream *provider.Error
	if errors.As(err, &upstream) {
		if upstream.Status == 402 {
			return Error{Status: 402, OpenAI: "insufficient_quota", Anthropic: "permission_error"}
		}
		if upstream.Status == 429 {
			return Error{Status: 429, OpenAI: "rate_limit_error", Anthropic: "rate_limit_error"}
		}
		if upstream.AccountFault {
			return Error{Status: 502, OpenAI: "credentials_error", Anthropic: "authentication_error"}
		}
		if upstream.Status == 503 && upstream.RetryAt > 0 {
			return Error{Status: 503, OpenAI: "upstream_error", Anthropic: "overloaded_error"}
		}
		if upstream.Status >= 400 && upstream.Status < 500 {
			return Error{Status: upstream.Status, OpenAI: "invalid_request_error", Anthropic: "invalid_request_error"}
		}
		return Error{Status: 502, OpenAI: "upstream_error", Anthropic: "overloaded_error"}
	}
	var terminal interface{ NonRetryableRequest() bool }
	if errors.As(err, &terminal) && terminal.NonRetryableRequest() {
		return Error{Status: http.StatusUnprocessableEntity, OpenAI: "invalid_request_error", Anthropic: "invalid_request_error"}
	}
	if errors.Is(err, NoAccount) {
		return Error{Status: http.StatusServiceUnavailable, OpenAI: "server_error", Anthropic: "overloaded_error"}
	}
	var mnf *ModelNotFound
	if errors.As(err, &mnf) {
		return Error{Status: http.StatusNotFound, OpenAI: "invalid_request_error", Anthropic: "invalid_request_error"}
	}
	var rl *RateLimited
	if errors.As(err, &rl) {
		return Error{Status: http.StatusTooManyRequests, OpenAI: "rate_limit_error", Anthropic: "rate_limit_error"}
	}

	var ue *codearts.UpstreamError
	if !errors.As(err, &ue) {
		// 凭据不可用、网络错误等：都归为网关侧问题（502），
		// 但凭据失效要给客户端一个「别重试、去登录」的明确信号。
		if codearts.IsCredentialsError(err) {
			return Error{Status: http.StatusBadGateway, OpenAI: "credentials_error", Anthropic: "authentication_error"}
		}
		return Error{Status: http.StatusBadGateway, OpenAI: "upstream_error", Anthropic: "overloaded_error"}
	}

	switch {
	case ue.Status == http.StatusServiceUnavailable && ue.RetryAt > 0:
		return Error{Status: http.StatusServiceUnavailable, OpenAI: "upstream_error", Anthropic: "overloaded_error"}
	case codearts.IsTransientUpstream(err):
		// 上游 5xx 用 502；并发上限（上游用 400 表达）与 429 用 429，
		// 让客户端知道「等一会再试」而不是「请求错了」。
		if ue.Status >= 500 {
			return Error{Status: http.StatusBadGateway, OpenAI: "upstream_error", Anthropic: "overloaded_error"}
		}
		return Error{Status: http.StatusTooManyRequests, OpenAI: "rate_limit_error", Anthropic: "rate_limit_error"}
	case ue.Status == http.StatusNotFound:
		return Error{Status: http.StatusNotFound, OpenAI: "invalid_request_error", Anthropic: "invalid_request_error"}
	case ue.Status == http.StatusOK:
		// 防御分支：业务错误不再产出 Status=200（`detectUpstreamError` 现在从
		// error_code 里取真实状态码，见 `statusFromCode`）。保留它只为兜住将来
		// 某个调用方又写出 `Status: 200` 的错误 —— 那属于客户端问题，不该报成网关故障。
		return Error{Status: http.StatusBadRequest, OpenAI: "invalid_request_error", Anthropic: "invalid_request_error"}
	case ue.Status >= 400 && ue.Status < 500:
		return Error{Status: http.StatusBadRequest, OpenAI: "invalid_request_error", Anthropic: "invalid_request_error"}
	default:
		return Error{Status: http.StatusBadGateway, OpenAI: "upstream_error", Anthropic: "overloaded_error"}
	}
}
