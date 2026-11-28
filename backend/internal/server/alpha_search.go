package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/apierr"
	"codearts2api/internal/catalog"
	"codearts2api/internal/protocol"
	"codearts2api/internal/provider"
	apicompat "codearts2api/internal/responsescompat"
	"codearts2api/internal/storage"
)

func (s *Server) handleAlphaSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeErr(w, 405, "仅支持 POST", "invalid_request_error")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeErr(w, 413, "搜索请求体超过限制或读取失败", "invalid_request_error")
		return
	}
	var req struct {
		Model string
	}
	if json.Unmarshal(body, &req) != nil || strings.TrimSpace(req.Model) == "" {
		writeErr(w, 400, "需要有效的 model 与搜索请求", "invalid_request_error")
		return
	}
	model, plan, err := s.Routing.Resolve(groupKey(r.Context()), s.Store.Settings(), req.Model)
	if err != nil {
		writeAPIErr(w, errOpenAI, err)
		return
	}
	native := func(m provider.Model) bool {
		if s.Providers == nil {
			return false
		}
		a, ok := s.Providers.Get(catalog.ModelProvider(m))
		if !ok {
			return false
		}
		_, ok = a.(provider.AlphaSearcher)
		return ok
	}
	hasNative := native(model)
	if plan != nil {
		for _, id := range plan.IDs {
			hasNative = hasNative || native(plan.Models[id])
		}
	}
	if hasNative {
		s.withKeyBudget(errOpenAI, func(w http.ResponseWriter, r *http.Request) { s.serveNativeAlphaSearch(w, r, body, req.Model) })(w, r)
		return
	}
	queries, err := protocol.AlphaSearchQueries(body)
	if err != nil {
		writeErr(w, 400, err.Error(), "invalid_request_error", "unsupported_search_control")
		return
	}
	requests := make([]provider.SearchRequest, 0, len(queries))
	for _, q := range queries {
		requests = append(requests, provider.SearchRequest{Query: q.Query, MaxResults: 5})
	}
	s.serveExternalSearchQueries(w, r, requests, "", errOpenAI, func(id string, _ storage.SearchService, out []*provider.SearchOutcome) {
		results := []apicompat.WebSearchResult{}
		seen := map[string]bool{}
		for _, batch := range out {
			for _, hit := range batch.Results {
				if !seen[hit.URL] {
					seen[hit.URL] = true
					results = append(results, apicompat.WebSearchResult{URL: hit.URL, Title: hit.Title, Snippet: hit.Snippet})
				}
			}
		}
		w.Header().Set("X-Request-ID", id)
		writeJSON(w, 200, apicompat.AlphaSearchResponse("turn"+id, results))
	})
}

func (s *Server) serveNativeAlphaSearch(w http.ResponseWriter, r *http.Request, body []byte, requested string) {
	r = beginInference(w, r, "alpha_search")
	start := time.Now()
	if err := s.Admission.CheckSearch(extractKey(r)); err != nil {
		writeAPIErr(w, errOpenAI, err)
		return
	}
	settings := s.Store.Settings()
	model, err := s.resolveModelForRequest(r, settings, requested)
	if err != nil {
		writeAPIErr(w, errOpenAI, err)
		return
	}
	if !settings.AllowCreditModels {
		writeErr(w, 403, "上游计费调用已关闭", "permission_error")
		return
	}
	if plan := mappedPlan(r.Context()); plan != nil {
		ids := plan.IDs[:0]
		for _, id := range plan.IDs {
			a, ok := s.Providers.Get(catalog.ModelProvider(plan.Models[id]))
			if ok {
				if _, ok = a.(provider.AlphaSearcher); ok {
					ids = append(ids, id)
				}
			}
		}
		plan.IDs = ids
	}
	r = r.WithContext(withRoutingModel(withRoutingSession(r, body), model.ID))
	timeout := time.Duration(settings.RequestTimeout) * time.Second
	if timeout <= 0 {
		timeout = 300 * time.Second
	}
	var out json.RawMessage
	acct, err := s.withAccountRetry(r.Context(), timeout, func(ctx context.Context, acct *accounts.Account) error {
		actual, upBody, err := s.prepareMappedAttempt(ctx, acct, model, body)
		if err != nil {
			return err
		}
		startAttempt(ctx, acct, actual.ID)
		a, cred, err := s.providerCredentials(ctx, acct)
		if err != nil {
			return err
		}
		search, ok := a.(provider.AlphaSearcher)
		if !ok {
			return &provider.Error{Status: 400, Message: "此上游没有独立搜索入口"}
		}
		_, _, nativeModel := provider.ParseModel(actual.ID)
		out, err = search.AlphaSearch(ctx, cred, provider.AlphaSearchRequest{Request: provider.Request{Model: nativeModel, Body: upBody, RequestID: requestID(ctx)}, ClientVersion: r.Header.Get("Version"), Originator: r.Header.Get("Originator"), UserAgent: r.Header.Get("User-Agent"), TurnMetadata: r.Header.Get("X-Codex-Turn-Metadata")})
		return err
	})
	// Routing above uses ordinary model permission; the ledger classifies this as search.
	if c, ok := r.Context().Value(usageContextKey{}).(*usageCapture); ok {
		c.kind = "search"
	}
	status := 200
	if err != nil {
		status = apierr.From(err).Status
	}
	s.record(r.Context(), extractKey(r), acct, model.ID, false, status, start, 0, 0, err)
	if err != nil {
		writeAPIErr(w, errOpenAI, err)
		return
	}
	writeJSON(w, 200, out)
}
