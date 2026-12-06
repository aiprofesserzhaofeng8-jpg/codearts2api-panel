package workbuddy

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"codearts2api/internal/provider"
)

func TestJSONBusinessRetryAfter(t *testing.T) {
	for _, tc := range []struct{ http, code, status int }{{200, 6004, 429}, {400, 6021, 503}, {429, 0, 429}, {503, 0, 503}, {401, 12153, 401}} {
		t.Run(fmt.Sprintf("%d/%d", tc.http, tc.code), func(t *testing.T) {
			deadline := time.Now().UTC().Truncate(time.Second).Add(time.Minute)
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", deadline.Format(http.TimeFormat))
				w.WriteHeader(tc.http)
				fmt.Fprintf(w, `{"code":%d}`, tc.code)
			}))
			defer up.Close()
			c := New()
			_, err := c.doJSON(context.Background(), Credentials{}, http.MethodGet, up.URL, nil, false)
			var failure *provider.Error
			if !errors.As(err, &failure) || failure.Status != tc.status {
				t.Fatalf("classification %v", err)
			}
			want := deadline.Unix()
			if tc.status == 401 {
				want = 0
			}
			if failure.RetryAt != want || failure.AccountFault != (tc.status == 401) {
				t.Fatalf("error=%+v deadline=%d want=%d", failure, failure.RetryAt, want)
			}
		})
	}
}
