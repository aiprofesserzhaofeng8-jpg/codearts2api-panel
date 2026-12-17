// Package egress routes account-owned HTTP requests through their immutable attempt binding.
package egress

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sync"
	"time"

	"codearts2api/internal/config"
	"codearts2api/internal/egress/proxyurl"
	"codearts2api/internal/egress/proxyutil"
)

type key struct{}
type binding struct {
	direct      bool
	pool        *Pool
	account, id string
	proxy       *config.EgressProxy
}
type Pool struct {
	mu      sync.Mutex
	entries map[poolKey]entry
}
type poolKey struct {
	base        *http.Transport
	account, id string
	revision    uint64
}
type entry struct {
	transport *http.Transport
	last      time.Time
}

func (p *Pool) Bind(ctx context.Context, account, id string, proxy *config.EgressProxy) context.Context {
	return p.BindRoute(ctx, account, id, proxy, false)
}

// BindRoute distinguishes an explicit direct fallback from an unbound account inheriting the service transport.
func (p *Pool) BindRoute(ctx context.Context, account, id string, proxy *config.EgressProxy, direct bool) context.Context {
	// The lease keeps its original selection even when credential resolution rereads the account.
	if current, ok := ctx.Value(key{}).(binding); ok && current.account == account {
		return ctx
	}
	if id == "" && p == nil && !direct {
		return ctx
	}
	returnContext := binding{pool: p, account: account, id: id, proxy: proxy, direct: direct && id == ""}
	return context.WithValue(ctx, key{}, returnContext)
}

type Error struct{ Name, Reason string }

func (e *Error) ServiceUnavailable() bool { return true }
func (e *Error) EgressFailure() string    { return e.Error() }
func (e *Error) Error() string            { return "出站代理 " + e.Name + "：" + e.Reason }

func (b binding) transport(base *http.Transport) (*http.Transport, error) {
	k := poolKey{base: base, account: b.account, id: b.id}
	if b.proxy != nil {
		k.revision = b.proxy.Revision
	}
	p := b.pool
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	if v, ok := p.entries[k]; ok {
		v.last = now
		p.entries[k] = v
		return v.transport, nil
	}
	tr := base.Clone()
	if tr.IdleConnTimeout == 0 || tr.IdleConnTimeout > 5*time.Minute {
		tr.IdleConnTimeout = 5 * time.Minute
	}
	if b.direct {
		tr.Proxy = nil
	} else {
		_, u, err := proxyurl.Parse(b.proxy.URL())
		if err != nil || u == nil {
			return nil, &Error{b.proxy.Name, "配置无效"}
		}
		previous := tr.OnProxyConnectResponse
		tr.OnProxyConnectResponse = func(ctx context.Context, u *url.URL, req *http.Request, resp *http.Response) error {
			if resp.StatusCode == http.StatusProxyAuthRequired {
				return &Error{b.proxy.Name, "代理认证失败"}
			}
			if previous != nil {
				return previous(ctx, u, req, resp)
			}
			return nil
		}
		// DialTLS hooks can bypass the SOCKS dialer. Only support compatible base transports.
		if tr.DialTLSContext != nil || tr.DialTLS != nil {
			return nil, &Error{b.proxy.Name, "平台 TLS 拨号器不支持代理"}
		}
		if err = proxyutil.ConfigureTransportProxy(tr, u); err != nil {
			return nil, &Error{b.proxy.Name, "无法配置网络出口"}
		}
	}
	var oldest poolKey
	var earliest time.Time
	for key, v := range p.entries {
		if now.Sub(v.last) > 5*time.Minute {
			v.transport.CloseIdleConnections()
			delete(p.entries, key)
			continue
		}
		if earliest.IsZero() || v.last.Before(earliest) {
			oldest = key
			earliest = v.last
		}
	}
	if len(p.entries) >= 256 {
		p.entries[oldest].transport.CloseIdleConnections()
		delete(p.entries, oldest)
	}
	if p.entries == nil {
		p.entries = make(map[poolKey]entry)
	}
	p.entries[k] = entry{tr, now}
	return tr, nil
}

func Do(client *http.Client, req *http.Request) (*http.Response, error) {
	b, ok := req.Context().Value(key{}).(binding)
	if !ok || (b.id == "" && !b.direct) {
		return client.Do(req)
	}
	if b.pool == nil {
		return nil, &Error{b.id, "代理传输未初始化"}
	}
	if b.proxy != nil && !b.proxy.Enabled {
		return nil, &Error{b.proxy.Name, "代理已停用"}
	}
	if b.proxy == nil && !b.direct {
		return nil, &Error{b.id, "未启用或绑定失效"}
	}
	base := client.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	t, ok := base.(*http.Transport)
	if !ok {
		return nil, &Error{b.id, "平台传输不支持指定出口"}
	}
	tr, err := b.transport(t)
	if err != nil {
		return nil, err
	}
	scoped := *client
	scoped.Transport = tr
	if b.direct {
		return scoped.Do(req)
	}
	resp, err := scoped.Do(req)
	if err != nil {
		if cause := req.Context().Err(); cause != nil {
			return nil, cause
		}
		if failure := Failure(err); failure != nil {
			return nil, failure
		}
		return nil, &Error{b.proxy.Name, "经此出口发出的请求失败"}
	}
	if resp.StatusCode == http.StatusProxyAuthRequired {
		resp.Body.Close()
		return nil, &Error{b.proxy.Name, "代理认证失败"}
	}
	return resp, nil
}
func Failure(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return nil
}

// ProxyBound lets direct-only transports reject a bound proxy before sending
// credentials. An explicit direct fallback has no proxy ID.
func ProxyBound(ctx context.Context) bool {
	b, ok := ctx.Value(key{}).(binding)
	return ok && (b.id != "" || b.proxy != nil)
}
