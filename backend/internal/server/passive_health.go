package server

import (
	"net/http"
	"strconv"
	"time"

	"codearts2api/internal/usage"
)

func (s *Server) handlePassiveHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeErr(w, 405, "仅支持读取健康统计", "invalid_request_error")
		return
	}
	params := r.URL.Query()
	to := time.Now().Unix()
	var err error
	if params.Has("to") {
		to, err = strconv.ParseInt(params.Get("to"), 10, 64)
	}
	from := max(int64(0), to-86400)
	if err == nil && params.Has("from") {
		from, err = strconv.ParseInt(params.Get("from"), 10, 64)
	}
	if err != nil || from < 0 || from > to {
		writeErr(w, 400, "统计时间范围无效", "invalid_request_error")
		return
	}
	q := usage.HealthQuery{From: from, To: to, Group: params.Get("group"), Provider: params.Get("provider"), Model: params.Get("model"), Protocol: params.Get("protocol")}
	writeJSON(w, 200, usage.PassiveHealth(s.Store.UsageSnapshot(), q))
}
