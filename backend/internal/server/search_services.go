package server

import (
	"codearts2api/internal/apierr"
	"codearts2api/internal/codearts"
	"codearts2api/internal/config"
	"codearts2api/internal/egress"
	"codearts2api/internal/provider"
	"codearts2api/internal/storage"
	"codearts2api/internal/websearch"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const searchServicesPath = "/admin/api/search-services"

func writeSearchError(w http.ResponseWriter, err error) {
	var upstream *provider.Error
	if errors.As(err, &upstream) {
		code := upstream.Code
		if code == "" {
			code = "search_upstream_error"
		}
		writeErr(w, upstream.Status, upstream.Message, apierr.From(err).OpenAI, code)
		return
	}
	writeAPIErr(w, errOpenAI, err)
}

func (s *Server) handleSearchServices(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	path := strings.TrimPrefix(r.URL.Path, searchServicesPath)
	id, action, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	var err error
	switch {
	case r.Method == "GET" && path == "":
		catalog := s.Store.SearchCatalog()
		services := make([]map[string]any, 0, len(catalog.Services))
		for _, v := range catalog.Services {
			row := map[string]any{"id": v.ID, "name": v.Name, "provider": v.Provider, "endpoint": v.Endpoint, "enabled": v.Enabled, "monthly_quota": v.Quota, "quota_used": v.UsageAt(time.Now()), "expires_at": v.Expires, "proxy_id": v.ProxyID, "api_key_set": v.APIKey != ""}
			if v.CooldownUntil != 0 {
				row["cooldown_until"] = v.CooldownUntil
			}
			services = append(services, row)
		}
		writeJSON(w, 200, map[string]any{"services": services, "revision": catalog.Revision, "default_service_id": catalog.DefaultID})
		return
	case r.Method == "PUT" && path == "/default":
		var body struct {
			ID       string `json:"service_id"`
			Revision uint64 `json:"expected_revision"`
		}
		if _, ok := decodeModelObject(w, r, 8192, &body, "service_id", "expected_revision"); !ok {
			return
		}
		err = s.Store.SetDefaultSearchService(body.ID, body.Revision)
	case (r.Method == "POST" && path == "") || (r.Method == "PATCH" && id != "" && action == ""):
		var body struct {
			storage.SearchServicePatch
			Revision uint64 `json:"expected_revision"`
		}
		if _, ok := decodeModelObject(w, r, 16384, &body, "expected_revision"); !ok {
			return
		}
		id, err = s.Store.SaveSearchService(id, body.SearchServicePatch, body.Revision)
	case r.Method == "DELETE" && id != "" && action == "":
		revision, e := strconv.ParseUint(r.URL.Query().Get("expected_revision"), 10, 64)
		if e != nil {
			writeErr(w, 400, "需要有效的配置版本", "invalid_request_error")
			return
		}
		err = s.Store.DeleteSearchService(id, revision)
	case r.Method == "POST" && id != "" && action == "test":
		for _, v := range s.Store.SearchCatalog().Services {
			if v.ID != id {
				continue
			}
			start := time.Now()
			out, _, _, e := s.searchWithFailover(r.Context(), codearts.RandomHex(16), "", v, provider.SearchRequest{Query: "DeepSeek", MaxResults: 2}, true)
			if e != nil {
				writeSearchError(w, e)
				return
			}
			writeJSON(w, 200, map[string]any{"latency_ms": time.Since(start).Milliseconds(), "result_count": len(out.Results), "results": out.Results})
			return
		}
		writeErr(w, 404, "搜索服务不存在", "invalid_request_error")
		return
	default:
		writeErr(w, 405, "不支持该操作", "invalid_request_error")
		return
	}
	if err != nil {
		writeModelError(w, err, 400)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "id": id})
}

func (s *Server) handleExternalSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "仅支持 POST", "invalid_request_error")
		return
	}
	var body struct {
		Query      string `json:"query"`
		MaxResults *int   `json:"max_results"`
		ServiceID  string `json:"service_id"`
	}
	if _, ok := decodeModelObject(w, r, 16384, &body, "query"); !ok {
		return
	}
	count := 5
	if body.MaxResults != nil {
		count = *body.MaxResults
	}
	if strings.TrimSpace(body.Query) == "" || count < 1 || count > 10 {
		writeErr(w, 400, "请输入搜索词，结果数须为 1–10", "invalid_request_error")
		return
	}
	s.serveExternalSearch(w, r, body.Query, count, body.ServiceID, errOpenAI, func(id string, v storage.SearchService, out *provider.SearchOutcome) {
		writeJSON(w, 200, map[string]any{"request_id": id, "service_id": v.ID, "provider": v.Provider, "results": out.Results})
	})
}

// Both public search protocols use the same atomic authorization, reservation and ledger.
func (s *Server) serveExternalSearch(w http.ResponseWriter, r *http.Request, query string, count int, serviceID string, style errStyle, respond func(string, storage.SearchService, *provider.SearchOutcome)) {
	s.serveExternalSearchQueries(w, r, []provider.SearchRequest{{Query: query, MaxResults: count}}, serviceID, style, func(id string, v storage.SearchService, out []*provider.SearchOutcome) { respond(id, v, out[0]) })
}

// A bounded query batch is one client request, with one reservation and ledger entry.
func (s *Server) serveExternalSearchQueries(w http.ResponseWriter, r *http.Request, queries []provider.SearchRequest, serviceID string, style errStyle, respond func(string, storage.SearchService, []*provider.SearchOutcome)) {
	fail := func(err error) {
		if style == errOpenAI {
			writeSearchError(w, err)
		} else {
			writeAPIErr(w, style, err)
		}
	}
	key := groupKey(r.Context())
	v, release, err := s.Store.BeginExternalSearch(key, serviceID)
	if err != nil {
		fail(err)
		return
	}
	defer release()
	id := codearts.RandomHex(16)
	for _, q := range queries {
		if !v.Automatic && v.Provider == "deepseek" && utf8.RuneCountInString(q.Query) > 128 {
			invalid := &provider.Error{Status: 400, Message: "DeepSeek 搜索词不能超过 128 个字符"}
			s.logSearchFailure(r.Context(), id, v, false, false, invalid, websearch.FailureInfo{Class: "local_validation"})
			fail(invalid)
			return
		}
	}
	start := time.Now()
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	out := make([]*provider.SearchOutcome, 0, len(queries))
	route := v
	attempts := 1 // A query batch is one attempt, plus actual provider retries.
	for _, q := range queries {
		if err = ctx.Err(); err != nil {
			break
		}
		var result *provider.SearchOutcome
		var n int
		result, v, n, err = s.searchWithFailover(ctx, id, key, route, q, false)
		attempts += max(0, n-1)
		if err != nil {
			break
		}
		out = append(out, result)
	}
	userID, _ := r.Context().Value(inferenceUserKey{}).(string)
	entry := storage.LogEntry{RequestID: id, RequestKind: "search", Protocol: "web_search", SearchServiceID: v.ID, Provider: v.Provider, UserID: userID, Time: start.Unix(), LatencyMS: time.Since(start).Milliseconds(), Attempts: attempts, Status: 200}
	if err != nil {
		entry.Status = apierr.From(err).Status
		entry.Err = err.Error()
	}
	if saveErr := s.Store.Record(entry, 0, key); saveErr != nil {
		writeAPIErr(w, style, storage.ErrUsagePersistence)
		return
	}
	if err != nil {
		fail(err)
		return
	}
	respond(id, v, out)
}

func (s *Server) searchWithFailover(ctx context.Context, requestID, key string, route storage.SearchService, query provider.SearchRequest, probe bool) (*provider.SearchOutcome, storage.SearchService, int, error) {
	id := route.ID
	if route.Automatic {
		id = ""
	}
	tried := map[string]bool{}
	var lastErr error
	last := route
	attempts := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil, last, attempts, err
		}
		v, p, err := s.Store.ReserveSearchAttempt(key, id, tried, probe)
		if err != nil {
			var problem *config.ModelError
			if lastErr != nil && errors.As(err, &problem) && problem.Reason == "search_pool_unavailable" {
				err = lastErr
			}
			return nil, last, attempts, err
		}
		tried[v.ID] = true
		last = v
		callCtx := ctx
		if p != nil {
			callCtx = s.Egress.Bind(ctx, "search/"+v.ID, v.ProxyID, p)
		}
		var result *provider.SearchOutcome
		info := websearch.FailureInfo{Class: "local_validation"}
		if v.Provider == "deepseek" && utf8.RuneCountInString(query.Query) > 128 {
			err = &provider.Error{Status: 400, Message: "DeepSeek 搜索词不能超过 128 个字符"}
		} else {
			attempts++
			limit := 20 * time.Second
			if route.Automatic {
				limit = 8 * time.Second
			}
			attemptCtx, cancel := context.WithTimeout(callCtx, limit)
			result, err = s.Search.External(attemptCtx, v.Provider, v.Endpoint, v.APIKey, query)
			if err != nil {
				info = websearch.InspectFailure(err)
				if errors.Is(attemptCtx.Err(), context.DeadlineExceeded) && info.Class != "proxy" && info.Status == 0 {
					info.Class = "timeout"
				}
			}
			cancel()
		}
		if err == nil {
			s.Store.ClearSearchCooldown(v.ID)
			return result, v, attempts, nil
		}
		s.logSearchFailure(ctx, requestID, v, route.Automatic, probe, err, info)
		recordCooldown := !probe && !errors.Is(ctx.Err(), context.Canceled)
		var cooldown time.Duration
		if recordCooldown {
			cooldown = info.Cooldown()
		}
		if e := s.Store.FailSearchAttempt(v, recordCooldown && egress.Failure(err) != nil, cooldown); e != nil {
			return nil, v, attempts, e
		}
		if !route.Automatic {
			return nil, v, attempts, err
		}
		lastErr = err
	}
}

func (s *Server) logSearchFailure(ctx context.Context, requestID string, v storage.SearchService, automatic, probe bool, err error, info websearch.FailureInfo) {
	status, code := apierr.From(err).Status, "search_upstream_error"
	var public *provider.Error
	if errors.As(err, &public) {
		status = public.Status
		if public.Code != "" {
			code = public.Code
		}
	}
	s.logger().LogAttrs(ctx, slog.LevelWarn, "external_search_failed",
		slog.String("event", "external_search_failed"),
		slog.String("request_id", requestID), slog.String("service_id", v.ID), slog.String("provider", v.Provider),
		slog.Bool("automatic", automatic), slog.Bool("admin_test", probe),
		slog.Int("upstream_status", info.Status), slog.Int("client_status", status),
		slog.String("code", code), slog.String("class", info.Class),
	)
}
