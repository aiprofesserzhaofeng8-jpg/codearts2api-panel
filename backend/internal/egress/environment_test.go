package egress

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// ProxyFromEnvironment reads its environment once per process.
func TestInheritedEnvironment(t *testing.T) {
	const marker = "PANEL_EGRESS_ENV_FIXTURE"
	if target := os.Getenv(marker); target != "" {
		res, err := send(new(Pool).Bind(t.Context(), "inherit", "", nil), http.DefaultClient, target, "")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		if err != nil || string(raw) != "inherited" {
			t.Fatal("wrong response")
		}
		return
	}
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Hostname() != "fixture.invalid" {
			t.Error("wrong destination")
		}
		fmt.Fprint(w, "inherited")
	}))
	defer svc.Close()
	cmd := exec.Command(os.Args[0], "-test.run=^TestInheritedEnvironment$")
	for _, v := range os.Environ() {
		key, _, _ := strings.Cut(v, "=")
		switch strings.ToUpper(key) {
		case "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "REQUEST_METHOD", marker:
			continue
		}
		cmd.Env = append(cmd.Env, v)
	}
	cmd.Env = append(cmd.Env, marker+"=http://fixture.invalid/", "HTTP_PROXY="+svc.URL)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
}
