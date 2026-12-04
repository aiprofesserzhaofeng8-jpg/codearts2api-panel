package websearch

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"codearts2api/internal/provider"
)

func TestSearchProviderContracts(t *testing.T) {
	for _, tc := range []struct{ kind, host, header, auth, body string }{
		{"brave", "api.search.brave.com", "X-Subscription-Token", "fixture", `{"web":{"results":[{"url":"https://example.org","description":"excerpt"}]}}`},
		{"tavily", "api.tavily.com", "Authorization", "Bearer fixture", `{"results":[{"url":"https://example.org","content":"excerpt"}]}`},
		{"exa", "api.exa.ai", "x-api-key", "fixture", `{"results":[{"url":"https://example.org","highlights":["excerpt"]}]}`},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			c := New()
			c.HTTP.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != tc.host || r.Header.Get(tc.header) != tc.auth {
					t.Fatal("incorrect endpoint or credential")
				}
				if tc.kind == "brave" {
					if r.Method != "GET" || r.URL.Query().Get("q") != "sample" || r.URL.Query().Get("count") != "2" {
						t.Fatal("incorrect Brave query")
					}
				} else {
					var b map[string]any
					if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&b) != nil || b["query"] != "sample" {
						t.Fatal("incorrect request")
					}
					if tc.kind == "exa" && b["numResults"] != float64(2) || tc.kind == "tavily" && b["max_results"] != float64(2) {
						t.Fatal("incorrect limit")
					}
				}
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			out, err := c.External(t.Context(), tc.kind, "", "fixture", provider.SearchRequest{Query: "sample", MaxResults: 2})
			if err != nil || len(out.Results) != 1 || out.Results[0].Snippet != "excerpt" {
				t.Fatal("incorrect result", err)
			}
		})
	}
}
