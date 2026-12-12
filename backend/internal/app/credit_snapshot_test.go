package app

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"codearts2api/internal/accounts"
	"codearts2api/internal/codearts"
	"codearts2api/internal/storage"
)

func TestAdminCreditSnapshotDeferredWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	st, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateSettings(func(cfg *storage.Settings) { cfg.AdminPassword = "fixture-password" }); err != nil {
		t.Fatal(err)
	}
	st.UpsertAccount(&accounts.Account{ID: "fixture", Enabled: true, NativeCredential: &codearts.Session{
		AccessKey: "fixture", SecretKey: "synthetic", CredentialKind: codearts.CredentialKindAKSK,
	}})
	if err := st.Save(); err != nil {
		t.Fatal(err)
	}
	s, err := Build(st)
	if err != nil {
		t.Fatal(err)
	}
	const token = "isolated-test-admin-session"
	if _, _, err := s.Users.Login(t.Context(), "admin", "fixture-password", token); err != nil {
		t.Fatal(err)
	}
	calls := 0
	s.Up.HTTP = &http.Client{Transport: lifecycleTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != codearts.CreditPath {
			t.Errorf("unexpected request: %s", r.URL.Path)
		}
		calls++
		const payload = `{"metrics":[{"name":"usageTotalPackageCredit","package_credit_amount":1000,"package_credit_used":250,"package_credit_remain":750}]}`
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(payload)), Request: r}, nil
	})}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	handler := s.Handler()
	for _, query := range []string{"", "", "&snapshot=1", "&fresh=1"} {
		req := httptest.NewRequest(http.MethodGet, "/admin/api/credits?id=fixture"+query, nil)
		req.AddCookie(&http.Cookie{Name: "codearts_session", Value: token})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"remaining":750`)) {
			t.Fatalf("missing balance: HTTP %d", w.Code)
		}
		after, err := os.Stat(path)
		if err != nil || !os.SameFile(before, after) {
			t.Fatal("unexpected snapshot write")
		}
	}
	if calls != 2 {
		t.Fatalf("upstream calls: %d", calls)
	}
	if err := st.Save(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(raw, []byte(`"credit_snapshot"`)) {
		t.Fatal("missing credit snapshot")
	}
	reopened, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	restarted, err := Build(reopened)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := restarted.Credits.Cached("fixture"); ok {
		t.Fatal("recovered value was used as a live cache hit")
	}
}
