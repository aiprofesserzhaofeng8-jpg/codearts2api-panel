package gateway

import (
	"context"
	"fmt"
	"time"
)

type TotalTimeout time.Duration

func (e TotalTimeout) Error() string {
	return fmt.Sprintf("请求超过网关总时限 %g 秒，已取消；可降低思考档位或在配置中调大请求超时", time.Duration(e).Seconds())
}
func (e TotalTimeout) GatewayTimeout() bool { return true }
func (e TotalTimeout) Unwrap() error        { return context.DeadlineExceeded }

func RequestContext(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout == 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeoutCause(ctx, timeout, TotalTimeout(timeout))
}
