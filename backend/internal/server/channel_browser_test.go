package server

import (
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Run after make frontend. Use only the disposable server and adapter created
// by this test. No production credentials or provider requests are needed.
func TestChannelConsole(t *testing.T) {
	if os.Getenv("CHANNEL_BROWSER_TEST") != "1" {
		t.Skip("set CHANNEL_BROWSER_TEST=1 for isolated Playwright acceptance")
	}
	s, f := channelServer(t)
	panel := httptest.NewServer(s.Handler())
	defer panel.Close()
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "node", "scripts/custom-channel-smoke.cjs")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "CHANNEL_TEST_BASE="+panel.URL, "NODE_PATH="+filepath.Join(root, "frontend", "node_modules"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("console: %v\n%s", err, out)
	}
	if f.chats.Load() != 1 || f.checks.Load() != 3 {
		t.Fatal("unexpected chat or catalog requests", f.chats.Load(), f.checks.Load())
	}
}
