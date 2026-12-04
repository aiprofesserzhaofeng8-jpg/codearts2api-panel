package providerhttp

import (
	"encoding/json"
	"net/http"
	"time"

	"codearts2api/internal/provider"
)

// ResponsesFailure translates declared failure events only. Match structured
// fields, never relay a free-form upstream message (it may quote user input).
func ResponsesFailure(name, event string, obj map[string]json.RawMessage) error {
	var detail struct{ Code, Type string }
	switch event {
	case "response.failed", "response.cancelled", "response.canceled":
		var response struct{ Error json.RawMessage }
		_ = json.Unmarshal(obj["response"], &response)
		_ = json.Unmarshal(response.Error, &detail)
	case "error":
		_ = json.Unmarshal(obj["error"], &detail)
		if detail.Code == "" {
			detail.Code = Field(obj, "code")
		}
	default:
		return nil
	}
	for _, code := range []string{detail.Code, detail.Type} {
		status, msg := 0, ""
		switch code {
		case "context_length_exceeded", "context_window_exceeded":
			status, msg = 400, "上下文超限，请缩短输入或压缩会话"
		case "invalid_request_error", "invalid_value", "unsupported_parameter":
			status, msg = 400, "上游拒绝了请求参数"
		case "content_policy_violation", "policy_violation", "cyber_policy":
			status, msg = 403, "上游策略拒绝了此请求"
		case "rate_limit_exceeded", "rate_limit_error", "usage_limit_reached":
			status, msg = 429, "上游限流，请稍后重试"
		case "server_error", "internal_server_error", "overloaded_error", "service_unavailable":
			status, msg = 502, "上游暂时无法处理请求"
		default:
			continue
		}
		return &provider.Error{Status: status, Code: code, Message: name + " " + msg + "（" + code + "）"}
	}
	return &provider.Error{Status: 502, Message: name + " 报告生成失败（" + event + "），原因未识别"}
}

func InvalidResponseEvent(name string) error {
	return &provider.Error{Status: 502, Message: name + " 返回的 Responses 事件格式无效"}
}

// A rate limit can arrive inside an HTTP 200 event stream. Attach the header
// deadline from the start of the response, just as for a direct HTTP 429.
func ResponsesRetryHint(err error, headers http.Header, received time.Time) error {
	if failure, ok := err.(*provider.Error); ok && failure.Status == 429 && failure.RetryAt == 0 {
		failure.RetryAt = retryTime(headers, received)
	}
	return err
}
