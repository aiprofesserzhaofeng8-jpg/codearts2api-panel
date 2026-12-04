package config

import (
	"net"
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

type EgressProxy struct {
	WarnDays     int    `json:"expiry_warn_days,omitempty"`
	CreatedAt    int64  `json:"created_at,omitempty"`
	ExpiresAt    int64  `json:"expires_at,omitempty"`
	FallbackMode string `json:"fallback_mode,omitempty"`
	BackupID     string `json:"backup_proxy_id,omitempty"`
	Expired      bool   `json:"expired,omitempty"`
	ID           string `json:"id"`
	Name         string `json:"name"`
	Protocol     string `json:"protocol"`
	Host         string `json:"host"`
	Port         int    `json:"port"`
	Username     string `json:"username,omitempty"`
	Password     string `json:"password,omitempty"`
	Enabled      bool   `json:"enabled"`
	Revision     uint64 `json:"revision"`
}

func (p EgressProxy) Validate() error {
	if strings.TrimSpace(p.Name) == "" || len(p.Name) > 100 || strings.IndexFunc(p.Name, unicode.IsControl) >= 0 {
		return ModelFailure(400, "invalid_proxy", "代理名称无效")
	}
	if p.WarnDays < 0 || p.ExpiresAt < 0 || p.ExpiresAt > 253402300799 || (p.FallbackMode != "" && p.FallbackMode != "none" && p.FallbackMode != "direct" && p.FallbackMode != "proxy") || (p.FallbackMode == "proxy") != (p.BackupID != "") {
		return ModelFailure(400, "invalid_fallback", "到期策略或备用代理无效")
	}
	switch p.Protocol {
	case "http", "https", "socks5", "socks5h":
	default:
		return ModelFailure(400, "invalid_proxy", "代理协议无效")
	}
	if p.Host == "" || len(p.Host) > 253 || strings.ContainsAny(p.Host, "/@?#%[]\\") || strings.IndexFunc(p.Host, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 || (strings.Contains(p.Host, ":") && net.ParseIP(p.Host) == nil) || p.Port < 1 || p.Port > 65535 {
		return ModelFailure(400, "invalid_proxy", "代理主机或端口无效")
	}
	if len(p.Username) > 256 || len(p.Password) > 1024 || (p.Password != "" && p.Username == "") {
		return ModelFailure(400, "invalid_proxy", "代理认证信息无效")
	}
	return nil
}
func (p EgressProxy) URL() string {
	u := url.URL{Scheme: p.Protocol, Host: net.JoinHostPort(p.Host, strconv.Itoa(p.Port))}
	if p.Username != "" {
		u.User = url.UserPassword(p.Username, p.Password)
	}
	return u.String()
}
