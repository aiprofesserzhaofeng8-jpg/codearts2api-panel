package egress

import (
	"bufio"
	"codearts2api/internal/config"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func route(s *httptest.Server, name string) *config.EgressProxy {
	scheme := "http"
	if s.TLS != nil {
		scheme = "https"
	}
	return &config.EgressProxy{ID: name, Name: name, Host: "127.0.0.1", Port: s.Listener.Addr().(*net.TCPAddr).Port, Protocol: scheme, Enabled: true, Revision: 1}
}
func send(ctx context.Context, c *http.Client, target, marker string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Account", marker)
	return Do(c, req)
}
func TestConcurrentRoutesAndInheritance(t *testing.T) {
	var direct atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { direct.Add(1) }))
	defer upstream.Close()
	var counts [2]atomic.Int32
	proxy := func(index int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Account") != fmt.Sprint(index) || r.URL.String() != upstream.URL+"/" {
				t.Error("request crossed routes")
			}
			counts[index].Add(1)
		}
	}
	a := httptest.NewServer(proxy(0))
	defer a.Close()
	b := httptest.NewTLSServer(proxy(1))
	defer b.Close()
	p := new(Pool)
	urls := []*config.EgressProxy{route(a, "A"), route(b, "B")}
	base := &http.Transport{TLSClientConfig: b.Client().Transport.(*http.Transport).TLSClientConfig.Clone()}
	defer base.CloseIdleConnections()
	client := &http.Client{Transport: base}
	var wg sync.WaitGroup
	for i := range 24 {
		wg.Go(func() {
			n := i % 2
			v := urls[n]
			resp, err := send(p.Bind(t.Context(), fmt.Sprint(n), v.ID, v), client, upstream.URL+"/", fmt.Sprint(n))
			if err != nil {
				t.Error(err)
				return
			}
			resp.Body.Close()
		})
	}
	wg.Wait()
	if counts[0].Load() != 12 || counts[1].Load() != 12 || direct.Load() != 0 {
		t.Fatal("incorrect route counts")
	}
	a.Close()
	if _, err := send(p.Bind(t.Context(), "0", "A", urls[0]), client, upstream.URL+"/", "0"); Failure(err) == nil || direct.Load() != 0 || counts[1].Load() != 12 {
		t.Fatal("fallback after outage", err)
	}
	resp, err := send(p.Bind(t.Context(), "1", "B", urls[1]), client, upstream.URL+"/", "1")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	resp, err = send(p.Bind(t.Context(), "inherit", "", nil), client, upstream.URL+"/", "0")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if direct.Load() != 1 {
		t.Fatal("original path lost")
	}
}
func TestRotationPreservesStreamAndOldAttempt(t *testing.T) {
	finish := make(chan struct{})
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: first\n")
		w.(http.Flusher).Flush()
		select {
		case <-finish:
			fmt.Fprint(w, "data: last\n\n")
		case <-r.Context().Done():
		}
	}))
	defer a.Close()
	defer close(finish)
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Proxy-Authorization") != "Basic dTpw" {
			t.Error("missing rotated credentials")
		}
		fmt.Fprint(w, "new")
	}))
	defer b.Close()
	v := route(a, "A")
	p := new(Pool)
	ctx := p.Bind(t.Context(), "account", v.ID, v)
	resp, err := send(ctx, http.DefaultClient, "http://fixture.invalid", "")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	if data, _ := reader.ReadString('\n'); data != "data: first\n" {
		t.Fatal(data)
	}
	next := route(b, "A")
	next.Revision = 2
	next.Username = "u"
	next.Password = "p"
	if frozen := p.Bind(ctx, "account", next.ID, next); frozen != ctx {
		t.Fatal("attempt rebound")
	}
	newer, err := send(p.Bind(t.Context(), "account", next.ID, next), http.DefaultClient, "http://fixture.invalid", "")
	if err != nil {
		t.Fatal(err)
	}
	defer newer.Body.Close()
	data, _ := io.ReadAll(newer.Body)
	if string(data) != "new" {
		t.Fatal(string(data))
	}
	finish <- struct{}{}
	if tail, _ := io.ReadAll(reader); string(tail) != "data: last\n\n" {
		t.Fatal("old stream truncated")
	}
}
func TestSOCKSOverridesInheritedProxyAndCancellation(t *testing.T) {
	for _, scheme := range []string{"socks5", "socks5h"} {
		t.Run(scheme, func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			reached := make(chan string, 1)
			go func() {
				c, e := listener.Accept()
				if e != nil {
					return
				}
				defer c.Close()
				c.SetDeadline(time.Now().Add(3 * time.Second))
				reader := bufio.NewReader(c)
				h := make([]byte, 2)
				if _, e = io.ReadFull(reader, h); e != nil {
					return
				}
				io.CopyN(io.Discard, reader, int64(h[1]))
				c.Write([]byte{5, 0})
				hdr := make([]byte, 5)
				if _, e = io.ReadFull(reader, hdr); e != nil || hdr[3] != 3 {
					return
				}
				name := make([]byte, hdr[4])
				io.ReadFull(reader, name)
				io.CopyN(io.Discard, reader, 2)
				reached <- string(name)
				io.Copy(io.Discard, reader)
			}()
			v := &config.EgressProxy{ID: "socks", Name: "socks", Protocol: scheme, Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, Enabled: true, Revision: 1}
			var inherited atomic.Int32
			base := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{}, Proxy: func(*http.Request) (*url.URL, error) { inherited.Add(1); return nil, errors.New("service proxy") }}}
			ctx, cancel := context.WithTimeout(new(Pool).Bind(t.Context(), "a", v.ID, v), 2*time.Second)
			defer cancel()
			result := make(chan error, 1)
			go func() { _, e := send(ctx, base, "http://fixture.invalid", ""); result <- e }()
			select {
			case name := <-reached:
				if name != "fixture.invalid" {
					t.Fatal(name)
				}
			case <-ctx.Done():
				t.Fatal("SOCKS handshake did not reach proxy")
			}
			cancel()
			if err = <-result; !errors.Is(err, context.Canceled) || inherited.Load() != 0 {
				t.Fatal(err)
			}
			_, err = send(t.Context(), base, "http://fixture.invalid", "")
			if err == nil || !strings.Contains(err.Error(), "service proxy") || inherited.Load() != 1 {
				t.Fatal("default lost")
			}
		})
	}
}

func TestSOCKSCompletesHTTPThroughRemoteName(t *testing.T) {
	for _, scheme := range []string{"socks5", "socks5h"} {
		t.Run(scheme, func(t *testing.T) {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			observed := make(chan string, 1)
			go func() {
				conn, e := ln.Accept()
				if e != nil {
					return
				}
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(3 * time.Second))
				in := bufio.NewReader(conn)
				var greeting [2]byte
				if _, e = io.ReadFull(in, greeting[:]); e != nil {
					return
				}
				io.CopyN(io.Discard, in, int64(greeting[1]))
				conn.Write([]byte{5, 0})
				var header [5]byte
				if _, e = io.ReadFull(in, header[:]); e != nil || header[3] != 3 {
					return
				}
				name := make([]byte, header[4])
				io.ReadFull(in, name)
				io.CopyN(io.Discard, in, 2)
				conn.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 80})
				req, e := http.ReadRequest(in)
				if e != nil {
					return
				}
				observed <- string(name) + req.URL.Path
				io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")
			}()
			p := &config.EgressProxy{Name: "fixture", ID: "socks", Protocol: scheme, Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Enabled: true, Revision: 1}
			ctx, cancel := context.WithTimeout(new(Pool).Bind(t.Context(), "a", p.ID, p), 3*time.Second)
			defer cancel()
			res, err := send(ctx, http.DefaultClient, "http://remote.fixture.invalid/check", "")
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			raw, err := io.ReadAll(res.Body)
			if err != nil || string(raw) != "ok" || <-observed != "remote.fixture.invalid/check" {
				t.Fatal("wrong SOCKS response or target")
			}
		})
	}
}

func TestExplicitDirectFallbackBypassesInheritedProxy(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(201) }))
	defer origin.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(202) }))
	defer proxy.Close()
	u, _ := url.Parse(proxy.URL)
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(u)}}
	pool := new(Pool)
	for _, tt := range []struct {
		direct bool
		status int
	}{{false, 202}, {true, 201}} {
		ctx := pool.BindRoute(t.Context(), "account", "", nil, tt.direct)
		ctx = pool.Bind(ctx, "account", "", nil)
		res, err := send(ctx, client, origin.URL, "")
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != tt.status {
			t.Fatalf("direct=%v got %d", tt.direct, res.StatusCode)
		}
	}
}
