package server

import (
	"bufio"
	"codearts2api/internal/releaseinfo"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"
)

var bootID = rand.Text()

type maintenanceState struct {
	Phase   string `json:"phase"`
	Target  string `json:"target,omitempty"`
	Message string `json:"message,omitempty"`
	Error   string `json:"error,omitempty"`
}

// Resolve from the actual managed release, never from an HTTP parameter.
func maintenanceSocket() string {
	exe, err := os.Executable()
	if runtime.GOOS != "linux" || err != nil {
		return ""
	}
	releases := filepath.Dir(filepath.Dir(exe))
	if filepath.Base(releases) != "releases" {
		return ""
	}
	path := filepath.Join(filepath.Dir(releases), "web-maintenance.sock")
	if info, err := os.Stat(path); err == nil && info.Mode()&os.ModeSocket != 0 {
		return path
	}
	return ""
}

func maintenanceCall(ctx context.Context, path, action, target string) (maintenanceState, error) {
	var state maintenanceState
	d := net.Dialer{Timeout: 2 * time.Second}
	conn, err := d.DialContext(ctx, "unix", path)
	if err != nil {
		return state, err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(4 * time.Second))
	if err = json.NewEncoder(conn).Encode(map[string]string{"action": action, "target": target}); err != nil {
		return state, err
	}
	// Read only the acknowledgement; the worker may outlive this process.
	raw, err := bufio.NewReader(io.LimitReader(conn, 2048)).ReadBytes('\n')
	if err != nil {
		return state, err
	}
	err = json.Unmarshal(raw, &state)
	if err == nil && state.Phase == "" {
		err = errors.New("empty worker response")
	}
	return state, err
}

func (s *Server) handleMaintenance(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", 405)
		return
	}
	action := "restart"
	if r.URL.Path == "/admin/api/version/rollback" {
		action = "rollback"
	}
	if r.URL.Path == "/admin/api/version/update" {
		action = "update"
	}
	var b struct {
		Target string `json:"target"`
	}
	if _, ok := decodeModelObject(w, r, 1024, &b); !ok {
		return
	}
	path := maintenanceSocket()
	if path == "" {
		writeErr(w, 503, "此实例尚未启用网页维护", "service_unavailable")
		return
	}
	if action == "update" {
		if s.ReleaseInfo == nil {
			writeErr(w, 409, "未识别运行版本", "invalid_request_error")
			return
		}
		status := s.ReleaseInfo.Check(r.Context())
		if status.State != "available" || status.Latest != b.Target {
			writeErr(w, 409, "请重新检查可用版本", "invalid_request_error")
			return
		}
	}
	if action == "rollback" {
		if s.ReleaseInfo == nil {
			writeErr(w, 409, "未识别运行版本", "invalid_request_error")
			return
		}
		versions, err := s.ReleaseInfo.RollbackVersions(r.Context())
		if err != nil {
			writeErr(w, 502, "获取回退版本失败", "upstream_error")
			return
		}
		if !slices.ContainsFunc(versions, func(v releaseinfo.RollbackVersion) bool { return v.Version == b.Target }) {
			writeErr(w, 400, "请选择列表中的旧版本", "invalid_request_error")
			return
		}
	}
	state, err := maintenanceCall(r.Context(), path, action, b.Target)
	if err != nil {
		writeErr(w, 503, "维护服务未响应，请重新读取状态", "service_unavailable")
		return
	}
	if state.Error != "" {
		writeErr(w, 409, "维护状态已变化，请刷新后重试", "invalid_request_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, state)
}

func (s *Server) handleRollbackVersions(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		http.Error(w, "method not allowed", 405)
		return
	}
	if s.ReleaseInfo == nil {
		writeErr(w, 409, "未识别运行版本", "invalid_request_error")
		return
	}
	rows, err := s.ReleaseInfo.RollbackVersions(r.Context())
	if err != nil {
		writeErr(w, 502, "获取回退版本失败", "upstream_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"versions": rows})
}
