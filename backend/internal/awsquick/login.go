package awsquick

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"codearts2api/internal/provider"
	"codearts2api/internal/providerhttp"
)

// The desktop discovery URL carries the callback port. Bind only loopback.
// Credentials remain in the staged login until the administrator confirms.
type loginRegistry struct {
	sync.Mutex
	flows map[string]*loginFlow
}
type loginFlow struct {
	sync.Mutex
	server *http.Server
	timer  *time.Timer
	raw    json.RawMessage
	issue  error
}

func (c *Client) ReleaseLogin(state string) {
	c.logins.Lock()
	f := c.logins.flows[state]
	delete(c.logins.flows, state)
	c.logins.Unlock()
	if f != nil {
		f.timer.Stop()
		f.server.Close()
	}
}
func (c *Client) BeginLogin(ctx context.Context, scope string) (provider.Login, error) {
	if scope != "global" {
		return provider.Login{}, invalid("Quick 范围须为 global")
	}
	c.logins.Lock()
	defer c.logins.Unlock()
	if len(c.logins.flows) >= 128 {
		return provider.Login{}, invalid("未完成授权过多")
	}
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return provider.Login{}, e
	}
	_, port, _ := net.SplitHostPort(l.Addr().String())
	nonce, state, verifier := rand.Text(), rand.Text(), rand.Text()+rand.Text()
	redirect := "http://127.0.0.1:" + port
	discovery := "https://quick.aws.com/sn?" + url.Values{"qwSurface": {"desktop:" + nonce + ":" + port + ":" + appVersion}}.Encode()
	f := &loginFlow{}
	mux := http.NewServeMux()
	var a credential
	var authURL string
	mux.HandleFunc("GET /callback", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		f.Lock()
		defer f.Unlock()
		q := r.URL.Query()
		if q.Get("nonce") != nonce {
			http.Error(w, "Invalid discovery callback", 400)
			return
		}
		if authURL == "" {
			region := q.Get("idcRegion")
			if region == "" {
				region = "us-east-1"
			}
			tenant := strings.TrimRight(q.Get("tenantUrl"), "/")
			if tenant == "" {
				tenant = "https://cell001.dp.appintegrations.us-east-1.prod.plato.ai.aws.dev"
			}
			issuerValue := q.Get("issuerUrl")
			if issuerValue == "" {
				issuerValue = q.Get("issuer")
			}
			issuer, err := url.Parse(issuerValue)
			if !validTenant(tenant) || !regionPattern.MatchString(region) || err != nil || issuer.Scheme != "https" || issuer.Host == "" || issuer.User != nil {
				f.issue = invalid("Quick 登录回调缺少有效的租户、签发方或区域")
				http.Error(w, "Invalid discovery details", 400)
				return
			}
			a = credential{Tenant: tenant, Region: region}
			base := "https://oidc." + region + ".amazonaws.com"
			reqCtx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
			defer cancel()
			m, err := c.post(reqCtx, base+"/client/register", map[string]any{"clientName": "CodeArts2API Quick", "clientType": "public", "scopes": []string{"quicksight:read_write"}, "grantTypes": []string{"authorization_code", "refresh_token"}, "redirectUris": []string{redirect}, "issuerUrl": issuer.String()}, "")
			if err != nil {
				f.issue = err
				http.Error(w, "Quick client registration failed", 502)
				return
			}
			a.ClientID = providerhttp.Field(m, "clientId")
			a.Secret = providerhttp.Field(m, "clientSecret")
			if a.ClientID == "" || a.Secret == "" {
				http.Error(w, "Invalid client registration", 502)
				return
			}
			digest := sha256.Sum256([]byte(verifier))
			authURL = base + "/authorize?" + url.Values{"response_type": {"code"}, "client_id": {a.ClientID}, "redirect_uri": {redirect}, "scope": {"quicksight:read_write"}, "state": {state}, "code_challenge": {base64.RawURLEncoding.EncodeToString(digest[:])}, "code_challenge_method": {"S256"}}.Encode()
		}
		w.Header().Set("Referrer-Policy", "no-referrer")
		http.Redirect(w, r, authURL, 302)
	})
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		f.Lock()
		defer f.Unlock()
		q := r.URL.Query()
		w.Header().Set("Cache-Control", "no-store")
		if q.Get("state") == state && q.Get("error") != "" {
			f.issue = invalid("Quick 授权被拒绝，请重新生成链接")
			http.Error(w, "Authorization declined", 400)
			return
		}
		if q.Get("state") != state || q.Get("code") == "" || authURL == "" {
			http.Error(w, "Invalid authorization callback", 400)
			return
		}
		if f.raw == nil {
			reqCtx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
			defer cancel()
			v, err := c.exchange(reqCtx, a, map[string]string{"grantType": "authorization_code", "code": q.Get("code"), "codeVerifier": verifier, "redirectUri": redirect})
			if err == nil {
				err = c.profile(reqCtx, &v)
			}
			if err != nil {
				f.issue = err
				http.Error(w, "Quick sign-in failed. Return to the panel.", 502)
				return
			}
			f.raw, _ = json.Marshal(v)
			f.issue = nil
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte("AWS Quick 授权完成。请返回面板检查授权并确认保存。"))
	})
	f.server = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 10 * time.Second}
	if c.logins.flows == nil {
		c.logins.flows = map[string]*loginFlow{}
	}
	c.logins.flows[state] = f
	f.timer = time.AfterFunc(10*time.Minute, func() { c.ReleaseLogin(state) })
	go f.server.Serve(l)
	return provider.Login{URL: discovery, State: state, ExpiresAt: time.Now().Add(10 * time.Minute).Unix()}, nil
}
func (c *Client) CheckLogin(ctx context.Context, scope, state string) (json.RawMessage, bool, error) {
	c.logins.Lock()
	f := c.logins.flows[state]
	c.logins.Unlock()
	if scope != "global" || f == nil {
		return nil, false, invalid("Quick 授权已过期")
	}
	f.Lock()
	defer f.Unlock()
	return f.raw, f.raw != nil, f.issue
}
