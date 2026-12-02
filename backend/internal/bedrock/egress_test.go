package bedrock

import (
	"codearts2api/internal/egress"
	"codearts2api/internal/testproxy"
	"testing"
)

func TestAccountProxyConnect(t *testing.T) {
	_, err := New().Models(testproxy.Via(t), []byte(testKey))
	if egress.Failure(err) == nil {
		t.Fatalf("expected CONNECT proxy failure, got %v", err)
	}
}
