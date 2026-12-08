package websearch

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"syscall"
	"time"

	"codearts2api/internal/egress"
)

// FailureInfo contains only values suitable for operational logs.
type FailureInfo struct {
	Status int
	Class  string
}

type attemptError struct {
	public error
	info   FailureInfo
}

func (e *attemptError) Error() string { return e.public.Error() }
func (e *attemptError) Unwrap() error { return e.public }

func observed(public error, status int, class string) error {
	return &attemptError{public, FailureInfo{status, class}}
}

func InspectFailure(err error) FailureInfo {
	var e *attemptError
	if errors.As(err, &e) {
		return e.info
	}
	return FailureInfo{Class: transportClass(err)}
}

func transportClass(err error) string {
	var dns *net.DNSError
	var network net.Error
	var record tls.RecordHeaderError
	var cert *tls.CertificateVerificationError
	var alert tls.AlertError
	var authority x509.UnknownAuthorityError
	switch {
	case egress.Failure(err) != nil:
		return "proxy"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &network) && network.Timeout():
		return "timeout"
	case errors.As(err, &dns):
		return "dns"
	case errors.As(err, &record), errors.As(err, &cert), errors.As(err, &alert), errors.As(err, &authority):
		return "tls"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "refused"
	case errors.Is(err, syscall.ECONNRESET):
		return "reset"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "eof"
	default:
		return "other"
	}
}

func responseStatus(resp *http.Response) int {
	if resp != nil {
		return resp.StatusCode
	}
	return 0
}

func bodyClass(err error) string {
	if err != nil {
		return transportClass(err)
	}
	return "invalid_response"
}

func (info FailureInfo) Cooldown() time.Duration {
	switch {
	case info.Class == "proxy" || info.Class == "canceled" || info.Class == "local_validation":
		return 0
	case info.Status == 401 || info.Status == 402 || info.Status == 403:
		return 5 * time.Minute
	case info.Status == 429 || info.Status >= 500 && info.Status < 600:
		return time.Minute
	case info.Status == 400:
		return 0
	case info.Class == "invalid_response":
		return time.Minute
	case info.Status >= 400 && info.Status < 500:
		return 0
	case info.Class != "http_status":
		return time.Minute
	default:
		return 0
	}
}
