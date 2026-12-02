package vertex

import (
	"codearts2api/internal/egress"
	"codearts2api/internal/provider"
	"codearts2api/internal/testproxy"
	"testing"
)

func TestAccountProxyConnect(t *testing.T) {
	c, raw := clientFixture(t)
	err := c.Stream(testproxy.Via(t), raw, provider.Request{Model: "gemini-fixture", Body: []byte(`{"messages":[{"role":"user","content":"hi"}]}`)}, func([]byte) error { return nil })
	if egress.Failure(err) == nil {
		t.Fatalf("expected CONNECT proxy failure, got %v", err)
	}
}
