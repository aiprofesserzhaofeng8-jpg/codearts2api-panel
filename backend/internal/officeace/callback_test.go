package officeace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"codearts2api/internal/provider"
)

func TestCallbackAndPollShareExchange(t *testing.T) {
	for _, first := range []string{"callback", "poll"} {
		t.Run(first, func(t *testing.T) {
			const state = "fixture-state-private"
			const code = "fixture-code-private"
			var tokens, polls, permissions atomic.Int32
			verifier := make(chan string, 4)
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case AuthStatePath:
					fmt.Fprintf(w, `{"state":%q}`, state)
				case AuthCodePath:
					polls.Add(1)
					fmt.Fprintf(w, `{"code":%q}`, code)
				case "/token":
					tokens.Add(1)
					verifier <- r.FormValue("code_verifier")
					if r.FormValue("code") != code {
						t.Error("wrong code")
					}
					fmt.Fprint(w, `{"credentials":{"access_key_id":"fixture-ak","secret_access_key":"fixture-sk","security_token":"fixture-ticket"}}`)
				case PermissionPath:
					permissions.Add(1)
					fmt.Fprint(w, `{"account_id":"fixture-account"}`)
				default:
					t.Error("unexpected endpoint")
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			c := New()
			c.CloudBase = srv.URL
			c.TokenURL = srv.URL + "/token"
			c.HTTP = srv.Client()
			ctx := context.Background()
			login, err := c.BeginLogin(ctx, "cn")
			if err != nil {
				t.Fatal(err)
			}
			callback := srv.URL + AuthCallbackPath + "?state=" + state + "&code=" + code
			input := callback
			if first == "poll" {
				input = ""
			}
			raw, ready, err := c.CheckCallback(ctx, "cn", login.State, input)
			if err != nil || !ready || !bytes.Contains(raw, []byte("fixture-account")) {
				t.Fatalf("ready %t, error %v", ready, err)
			}
			for _, again := range []string{callback, "", callback} {
				got, ok, err := c.CheckCallback(ctx, "cn", state, again)
				if !ok || err != nil || !bytes.Equal(raw, got) {
					t.Fatal("lost successful exchange")
				}
			}
			_, _, err = c.CheckCallback(ctx, "cn", state, callback+"-different")
			if !errors.Is(err, provider.ErrLoginCallbackConflict) {
				t.Fatal("missing conflict")
			}
			if tokens.Load() != 1 || permissions.Load() != 1 || (polls.Load() == 1) != (first == "poll") || <-verifier != c.logins[state].CodeVerifier {
				t.Fatal("unexpected exchange, poll or PKCE verifier")
			}
		})
	}
}

func TestCallbackValidation(t *testing.T) {
	const state = "secret-state-fixture"
	const code = "secret-code-fixture"
	c := New()
	c.logins[state] = &loginSession{State: state, Expires: time.Now().Add(time.Minute)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("invalid callback reached token endpoint")
		w.WriteHeader(500)
	}))
	defer srv.Close()
	c.TokenURL = srv.URL
	uri := DefaultRedirectURI + "?state=" + state + "&code=" + code
	for name, input := range map[string]string{
		"bad URL": "%", "host": strings.Replace(uri, ".com/", ".com.evil.test/", 1), "http": strings.Replace(uri, "https:", "http:", 1), "path": strings.Replace(uri, "callback", "other", 1), "userinfo": strings.Replace(uri, "://", "://u@", 1), "fragment": uri + "#x", "empty fragment": uri + "#", "wrong state": strings.Replace(uri, state, "wrong", 1), "duplicate state": uri + "&state=" + state, "duplicate code": uri + "&code=" + code, "duplicate other": uri + "&x=1&x=1", "missing code": DefaultRedirectURI + "?state=" + state, "overlong": uri + strings.Repeat("x", 513), "non ASCII": uri + "%FF", "control": uri + "%0A", "bad escape": uri + "%", "denied": uri + "&error=" + code, "description": uri + "&error_description=" + state,
	} {
		t.Run(name, func(t *testing.T) {
			_, ready, err := c.CheckCallback(context.Background(), "cn", state, input)
			if ready || err == nil || strings.Contains(err.Error(), code) || strings.Contains(err.Error(), state) {
				t.Fatal("invalid or leaking validation result")
			}
			if (name == "denied" || name == "description") && !strings.Contains(err.Error(), "授权失败") {
				t.Fatal("missing authorization failure")
			}
		})
	}
	c.logins[state].Expires = time.Now().Add(-time.Minute)
	for _, key := range []string{state, "unknown"} {
		_, _, err := c.CheckCallback(context.Background(), "cn", key, uri)
		if err == nil || !strings.Contains(err.Error(), "过期") || strings.Contains(err.Error(), state) {
			t.Fatal("missing session accepted")
		}
	}
}

func TestEmptyCallbackPollStatus(t *testing.T) {
	for _, status := range []int{202, 404} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != AuthCodePath {
					t.Error("unexpected route")
				}
				w.WriteHeader(status)
			}))
			defer srv.Close()
			c := New()
			c.CloudBase = srv.URL
			c.logins["fixture"] = &loginSession{State: "fixture", Expires: time.Now().Add(time.Minute)}
			_, ready, err := c.CheckCallback(context.Background(), "cn", "fixture", "")
			if ready || (err == nil) != (status == 202) {
				t.Fatal("unexpected poll result")
			}
			if status == 404 && !strings.Contains(err.Error(), "授权码已过期") {
				t.Fatal(err)
			}
		})
	}
}
