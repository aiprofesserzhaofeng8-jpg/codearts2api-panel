# Account egress transport

The proxyurl parser, parser tests and proxyutil dialer derive from
Wei-Shaw and Sub2API contributors, revision
[0f6671457132425d1b84f3d80536b53e02942424](https://github.com/Wei-Shaw/sub2api/tree/0f6671457132425d1b84f3d80536b53e02942424/backend/internal/pkg).
Original paths are proxyurl/parse.go, proxyurl/parse_test.go and proxyutil/dialer.go.
Local changes redact parse errors, clear inherited HTTP proxy callbacks for SOCKS and require cancelable dialing.
See LICENSE and COPYING. Build the replacement library with the panel using build.sh.

The independent proxy page follows frontend/src/views/admin/ProxiesView.vue at
the same revision. Proxy transfer fields follow backend/internal/handler/admin/proxy_data.go.
Expiry traversal and quality scoring follow backend/internal/service/proxy_fallback.go
and admin_proxy.go. The panel uses its own admin session, JSON state transaction,
account leases and console theme.
