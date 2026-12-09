package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"

	"codearts2api/internal/codearts"
	"codearts2api/internal/egress"
	"codearts2api/internal/gateway"
	"codearts2api/internal/provider"
)

func (s *Server) logger() *slog.Logger {
	if s.Logger == nil {
		return slog.New(slog.DiscardHandler)
	}
	return s.Logger
}

// Only project-owned categories and numeric statuses cross the log boundary.
func failureClass(err error) (string, int) {
	var idle idleTimeout
	var external *provider.Error
	var native *codearts.UpstreamError
	var empty *provider.EmptyCompletion
	var transport *provider.TransportError
	var network net.Error
	var status int
	switch {
	case errors.As(err, &idle):
		return "idle_timeout", 0
	case errors.Is(err, context.Canceled):
		return "canceled", 0
	case errors.As(err, &transport) && transport.FailureKind() == "response_header_timeout":
		return "header_timeout", 0
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline", 0
	case egress.Failure(err) != nil:
		return "proxy", 0
	case errors.As(err, &empty):
		return "empty_completion", 0
	case errors.As(err, &external):
		status = external.Status
		if external.ContentBlocked {
			return "content_blocked", status
		}
		if external.Code == "ServiceQuotaExceededException" && status == 402 {
			return "credit_exhausted", status
		}
		if external.AccountFault {
			return "auth", status
		}
	case errors.As(err, &native):
		status = native.Status
		if (status == 400 || status == 403) && native.PromptBlocked() {
			return "content_blocked", status
		}
		if codearts.IsCreditExhausted(err) {
			return "credit_exhausted", status
		}
	case codearts.IsCredentialsError(err):
		return "auth", 0
	case errors.As(err, &network) && network.Timeout():
		return "deadline", 0
	case errors.As(err, &transport), errors.As(err, &network), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "transport", 0
	}
	switch {
	case status == 429:
		return "rate_limited", status
	case status == 401 || status == 403:
		return "auth", status
	case status >= 400 && status < 500:
		return "bad_request", status
	case status >= 500 && status < 600:
		return "upstream_5xx", status
	default:
		return "other", status
	}
}

type eventSource struct{ platform, id, model string }

func (s *Server) failureEvent(ctx context.Context, event string, src eventSource, attempt int, err error, extra ...slog.Attr) {
	l := s.logger()
	if !l.Enabled(ctx, slog.LevelWarn) {
		return
	}
	class, status := failureClass(err)
	attrs := []slog.Attr{slog.String("event", event), slog.String("error_class", class)}
	if id := requestID(ctx); id != "" {
		attrs = append(attrs, slog.String("request_id", id))
	}
	if src.platform != "" {
		attrs = append(attrs, slog.String("platform", src.platform))
	}
	if src.id != "" {
		attrs = append(attrs, slog.String("account_id", src.id))
	}
	if src.model != "" {
		attrs = append(attrs, slog.String("model", src.model))
	}
	if attempt > 0 {
		attrs = append(attrs, slog.Int("attempt", attempt))
	}
	if status > 0 {
		attrs = append(attrs, slog.Int("status", status))
	}
	l.LogAttrs(ctx, slog.LevelWarn, event, append(attrs, extra...)...)
}

func (s *Server) credentialRefreshFailed(ctx context.Context, platform, id string, err error) {
	model, _ := ctx.Value(routingModelKey{}).(string)
	s.failureEvent(ctx, "credential_refresh_failed", eventSource{platform, id, model}, requestAttempts(ctx), err)
}

func (s *Server) attemptFailed(a gateway.RetryAttempt, err error, n int, decision gateway.RetryDecision) {
	action := "stop"
	switch {
	case decision.Stop:
	case decision.Backoff:
		action = "backoff"
	case decision.Exclude:
		action = "exclude"
	}
	attrs := []slog.Attr{slog.String("decision", action)}
	if code := attemptErrorCode(err); code != "" {
		attrs = append(attrs, slog.String("code", code))
	}
	if c, ok := a.Context.Value(usageContextKey{}).(*usageCapture); ok && c.attempts > 0 {
		n = c.attempts
		if c.attemptDurationMS != nil {
			attrs = append(attrs, slog.Int64("duration_ms", *c.attemptDurationMS))
		}
	}
	if decision.Backoff && decision.Exclude {
		attrs = append(attrs, slog.Bool("exclude_account", true))
	}
	s.failureEvent(a.Context, "upstream_attempt_failed", eventSource{a.Account.ProviderID(), a.Account.ID, a.Model}, n, err, attrs...)
}

func (s *Server) logCooldown(ctx context.Context, event string, src eventSource, err error, until int64) {
	if until > 0 {
		s.failureEvent(ctx, event, src, requestAttempts(ctx), err, slog.Int64("cooldown_until", until))
	}
}

// attemptErrorCode never derives a code from arbitrary error text.
func attemptErrorCode(err error) string {
	var external *provider.Error
	var native *codearts.UpstreamError
	var code string
	switch {
	case errors.As(err, &external):
		code = external.Code
	case errors.As(err, &native):
		code = native.LogCode()
	}
	if len(code) == 0 || len(code) > 64 {
		return ""
	}
	for _, c := range code {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '_', c == '.', c == ':', c == '-':
		default:
			return ""
		}
	}
	return code
}
