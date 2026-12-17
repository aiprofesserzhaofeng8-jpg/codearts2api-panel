package custom

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"codearts2api/internal/providerhttp"
)

var (
	hostLabel      = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
	prefixSegment  = regexp.MustCompile(`^[a-zA-Z0-9._~-]+$`)
	errDestination = errors.New("自定义渠道只支持公网 HTTPS 直连（端口 443），请填写 API 前缀")
)

// Restrict IPv6 to allocated global unicast, excluding special assignments,
// documentation and transition prefixes. Unmap before checking IPv4 ranges.
var reserved = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

func publicIP(ip netip.Addr) bool {
	if ip.Zone() != "" {
		return false
	}
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Is6() && ip.As16()[0]>>5 != 1 {
		return false
	}
	for _, p := range reserved {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

func apiBase(input string) (string, error) {
	input = strings.TrimSpace(input)
	u, err := url.Parse(input)
	if err != nil || len(input) > 1024 || u.Scheme != "https" || u.User != nil || u.Host == "" || strings.ContainsAny(input, "?#%") || strings.HasSuffix(u.Host, ":") || u.Port() != "" && u.Port() != "443" {
		return "", errDestination
	}
	host := u.Hostname()
	if ip, err := netip.ParseAddr(host); err == nil {
		if !publicIP(ip) {
			return "", errDestination
		}
	} else {
		if len(host) > 253 || !strings.Contains(host, ".") || strings.ContainsAny(u.Host, "[]") {
			return "", errDestination
		}
		for _, label := range strings.Split(host, ".") {
			if !hostLabel.MatchString(label) {
				return "", errDestination
			}
		}
	}
	u.Path = strings.TrimSuffix(u.Path, "/")
	if u.Path != "" {
		for _, part := range strings.Split(strings.TrimPrefix(u.Path, "/"), "/") {
			if !prefixSegment.MatchString(part) || part == "." || part == ".." {
				return "", errDestination
			}
		}
		p := strings.ToLower(u.Path)
		if strings.HasSuffix(p, "/models") || strings.HasSuffix(p, "/chat/completions") {
			return "", errDestination
		}
	}
	u.Host = strings.ToLower(strings.TrimSuffix(u.Host, ":443"))
	return u.String(), nil
}

type resolver func(context.Context, string, string) ([]netip.Addr, error)
type dialer func(context.Context, string, string) (net.Conn, error)

// Resolve once per connection. Every answer must pass before the first dial.
// Dial the literal address while net/http keeps the original Host and TLS name.
func publicDial(lookup resolver, dial dialer) dialer {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil || port != "443" {
			return nil, errDestination
		}
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		ips, err := lookup(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, errDestination
		}
		for _, ip := range ips {
			if !publicIP(ip) {
				return nil, errDestination
			}
		}
		for _, ip := range ips {
			var conn net.Conn
			conn, err = dial(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
			if err == nil || ctx.Err() != nil {
				return conn, err
			}
		}
		return nil, err
	}
}

func directClient() *http.Client {
	c := providerhttp.New()
	tr := c.Transport.(*http.Transport)
	tr.Proxy = nil
	tr.DialContext = publicDial(net.DefaultResolver.LookupNetIP, (&net.Dialer{}).DialContext)
	tr.MaxResponseHeaderBytes = 64 << 10
	return c
}
