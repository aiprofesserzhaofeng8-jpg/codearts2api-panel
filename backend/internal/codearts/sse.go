package codearts

import (
	"codearts2api/internal/protocol"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// AggregateSSE is a source compatibility delegate. Shared code uses protocol.AggregateSSE.
func AggregateSSE(chunks [][]byte) ([]byte, error) { return protocol.AggregateSSE(chunks) }

// UpstreamBusinessError 把「HTTP 200 但业务失败」包装成可分类的 UpstreamError。
//
// status 是业务状态码（见 statusFromCode），用于区分「请求有问题」和「账号有问题」。
func UpstreamBusinessError(status int, msg string) error {
	if status <= 0 {
		status = http.StatusBadRequest
	}
	return &UpstreamError{Status: status, Message: msg}
}

// transientCodes 是「换个时机重试即可」的上游业务码，不应计为账号故障。
//
// TM.00001041 是实测到的并发会话上限（每个账号 3 个并发会话）。
var transientCodes = []string{
	"TM.00001041",
}

// asUpstreamError 取出错误链里的 *UpstreamError，取不到返回 nil。
//
// 所有分类函数都走它，而不是裸类型断言：只要有一层包装（fmt.Errorf("...: %w")），
// 裸断言就会静默返回「不是上游错误」，把整个分类逻辑短路 —— 账号又被误标，
// 或者临时故障不再重试，都不会有任何报错。
func asUpstreamError(err error) *UpstreamError {
	var ue *UpstreamError
	if errors.As(err, &ue) {
		return ue
	}
	return nil
}

// IsCreditExhausted matches the CodeArts account-level credit rejection.
func IsCreditExhausted(err error) bool {
	ue := asUpstreamError(err)
	if ue == nil || ue.Status != http.StatusBadRequest {
		return false
	}
	const code = "TM.00001050"
	if strings.HasPrefix(ue.Message, code+": ") {
		return true
	} // normalized business envelope
	var body struct {
		Code string `json:"error_code"`
	}
	return json.Unmarshal([]byte(ue.Message), &body) == nil && body.Code == code
}

// IsTransientUpstream 报告一个上游错误是否属于临时性故障。
//
// 临时性故障（并发上限、429、5xx）换账号或稍后重试即可，
// 不应该把账号标记为「不可用」—— 否则一次并发打满就会让健康账号被熔断。
func IsTransientUpstream(err error) bool {
	ue := asUpstreamError(err)
	if ue == nil {
		return false
	}
	if ue.Status == http.StatusTooManyRequests || ue.Status >= 500 {
		return true
	}
	for _, code := range transientCodes {
		if strings.Contains(ue.Message, code) {
			return true
		}
	}
	return false
}

// clientRequestStatuses 是「请求本身有问题」会用到的状态码。
//
// 400 参数越界 / 422 语义不合法 / 413 体积超限，三者都只能由客户端改请求解决。
// 401 / 403 / 404 刻意不在此列：它们更可能是账号或上游侧的问题。
var clientRequestStatuses = []int{
	http.StatusBadRequest,
	http.StatusRequestEntityTooLarge,
	http.StatusUnprocessableEntity,
}

// credentialCodes 是「账号侧」的签名 / 凭据类错误码。
//
// 上游有时把它们放在 HTTP 400 的业务错误里返回。这类错误换账号或重新登录才有意义，
// 绝不能因为状态码是 4xx 就被当成「客户端请求非法」而放过 —— 那会让真正失效的
// 账号继续留在池子里，每次都白试一次。
var credentialCodes = []string{
	"APIG.0301", "APIG.0303",
	"STS5.1804", "STS5.1806",
	"invalid_grant",
}

// IsClientRequestError 报告这个上游错误是否由**请求本身**引起，与账号无关。
//
// 上游对参数非法（max_tokens 越界、temperature 越界、tools 超长等）会返回
// 业务码 400 / 413 / 422。这类错误换哪个账号都一样，绝不能计入账号故障 ——
// 否则任何一个客户端发错一次参数，就会把健康账号标成 error 并累加失败数。
//
// 判定是「状态码 + 排除项」，不是只看 4xx：
//   - 400 / 413 / 422 默认归为请求问题；
//   - 但「空 body 的 400」是「该模型只支持流式」，有自己的重试路径，不是参数问题；
//   - 凭据 / 签名类错误码哪怕用 400 表达，也必须计入账号故障。
func IsClientRequestError(err error) bool {
	ue := asUpstreamError(err)
	if ue == nil {
		return false
	}
	matched := false
	for _, status := range clientRequestStatuses {
		if ue.Status == status {
			matched = true
			break
		}
	}
	if !matched {
		return false
	}
	if IsEmptyRejection(ue) {
		return false
	}
	for _, code := range credentialCodes {
		if strings.Contains(ue.Message, code) {
			return false
		}
	}
	return true
}

// IsEmptyRejection 报告一个上游错误是否是「空 body 的 4xx」。
//
// 上游对只支持流式的模型会这样回：HTTP 400，body 长度为 0。
// 这类错误值得用流式重试一次。
func IsEmptyRejection(err error) bool {
	ue := asUpstreamError(err)
	if ue == nil {
		return false
	}
	return ue.Status >= 400 && ue.Status < 500 && strings.TrimSpace(ue.Message) == ""
}
