package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/catalog"
	"codearts2api/internal/config"
	"codearts2api/internal/gateway"
	"codearts2api/internal/provider"
	"codearts2api/internal/storage"
)

type channelConfigurator interface {
	accounts.ChannelAdapter
	ConfiguredModels(json.RawMessage, []string) ([]provider.Model, error)
}

func (s *Server) channelConfigurator(w http.ResponseWriter) channelConfigurator {
	w.Header().Set("Cache-Control", "no-store")
	if s.Providers != nil {
		a, _ := s.Providers.Get(provider.Custom)
		if c, ok := a.(channelConfigurator); ok {
			return c
		}
	}
	writeErr(w, 503, "自定义渠道尚未就绪", "server_error")
	return nil
}

type channelMapping struct {
	Model  string `json:"model"`
	Public string `json:"public"`
}

type channelCreate struct {
	accounts.ChannelInput
	AdditionalKeys []string               `json:"additional_keys"`
	Mappings       []channelMapping       `json:"mappings"`
	Groups         []storage.ChannelGroup `json:"groups"`
	NewGroup       string                 `json:"new_group"`
	Revision       uint64                 `json:"revision"`
}

func (s *Server) handleChannels(w http.ResponseWriter, r *http.Request) {
	c := s.channelConfigurator(w)
	if c == nil {
		return
	}
	if r.Method == http.MethodGet {
		s.listChannels(w, c)
		return
	}
	if r.Method != http.MethodPost {
		writeErr(w, 405, "仅支持 GET 和 POST", "invalid_request_error")
		return
	}
	var in channelCreate
	if !decodeUserBodyLimit(w, r, &in, 160<<10) {
		return
	}
	if len(in.AdditionalKeys) > 15 || len(in.Mappings) < 1 || len(in.Mappings) > 64 {
		writeErr(w, 400, "请选择 1–64 个模型，并提供 1–16 把密钥", "invalid_request_error")
		return
	}
	raw, public := make([]string, len(in.Mappings)), make([]string, len(in.Mappings))
	for i, m := range in.Mappings {
		raw[i], public[i] = m.Model, m.Public
	}
	keys := append([]string{in.Key}, in.AdditionalKeys...)
	members := make([]storage.ChannelMember, 0, len(keys))
	ids := make([]string, 0, len(keys))
	seen := map[string]bool{}
	for i, key := range keys {
		if key == "" || seen[key] {
			writeErr(w, 400, "密钥为空或重复，请检查后重试", "invalid_request_error")
			return
		}
		seen[key] = true
		draft := in.ChannelInput
		draft.Key = key
		if len(keys) > 1 {
			draft.Name = fmt.Sprintf("%s · %02d", strings.TrimSpace(draft.Name), i+1)
		}
		a, err := accounts.NewChannelDraft(c, draft)
		if strings.TrimSpace(in.Name) == "" || err != nil {
			writeErr(w, 400, "请核对渠道名称、地址和密钥", "invalid_request_error")
			return
		}
		if strings.Contains(in.NewGroup, key) || strings.Contains(a.Name, key) || strings.Contains(in.Base, key) ||
			slices.ContainsFunc(public, func(name string) bool { return strings.Contains(name, key) }) {
			writeErr(w, 400, "名称和地址不能包含渠道密钥", "invalid_request_error")
			return
		}
		models, err := c.ConfiguredModels(a.Credentials, raw)
		if err != nil {
			writeErr(w, 400, "上游型号无效或重复", "invalid_request_error")
			return
		}
		list := catalog.AccountObservation(a, models)
		delta, _ := list.Diff(nil)
		snap := &accounts.ModelSnapshot{List: accounts.ModelList(*list), Delta: delta, First: true, Published: map[string]accounts.ModelObservation{}}
		for _, m := range list.Models {
			snap.Published[m.ID] = m
		}
		members = append(members, storage.ChannelMember{Account: a, Snapshot: snap})
		ids = append(ids, a.ID)
	}
	if err := s.Store.ConfigureChannel(members, public, in.Revision, in.Groups, in.NewGroup); err != nil {
		writeModelError(w, err, 500)
		return
	}
	writeJSON(w, 200, map[string]any{"account_id": ids[0], "account_ids": ids})
}

func (s *Server) listChannels(w http.ResponseWriter, c channelConfigurator) {
	snapshot := s.Store.UnifiedSnapshot()
	groups := s.Store.CanonicalGroups()
	options := make([]map[string]any, 0, len(groups))
	for _, g := range groups {
		options = append(options, map[string]any{"id": g.ID, "name": g.Name, "revision": g.Revision, "allowlist_enabled": g.AllowlistEnabled})
	}
	aliases := map[string][]string{}
	names := make([]string, 0, len(snapshot.Models))
	for _, m := range snapshot.Models {
		names = append(names, m.Name)
		for _, src := range m.Sources {
			if strings.HasPrefix(src.ID, "custom/") {
				aliases[src.ID] = append(aliases[src.ID], m.Name)
			}
		}
	}
	rows := []map[string]any{}
	health := s.Store.ModelHealthSnapshot()
	now := time.Now().Unix()
	for _, a := range s.Store.Accounts() {
		if a.ProviderID() != provider.Custom {
			continue
		}
		_, snap := s.Store.ModelSyncTarget(a.ID)
		ids := []string{}
		if snap != nil {
			for id := range snap.Published {
				ids = append(ids, id)
			}
			slices.Sort(ids)
		}
		mappings := []channelMapping{}
		for _, id := range ids {
			labels := aliases[provider.ModelID(provider.Custom, a.ID, id)]
			if len(labels) == 0 {
				labels = []string{""}
			}
			for _, name := range labels {
				mappings = append(mappings, channelMapping{id, name})
			}
		}
		members := []string{}
		for _, g := range groups {
			if slices.Contains(g.AccountIDs, a.ID) {
				members = append(members, g.Name)
			}
		}
		cooling := make(map[string]int64)
		for _, id := range ids {
			if until := health[a.ID][provider.ModelID(provider.Custom, a.ID, id)].CooldownUntil; until > now {
				cooling[id] = until
			}
		}
		row := map[string]any{
			"id": a.ID, "name": a.Name, "enabled": a.Enabled, "paused": a.Paused,
			"base_url": c.ChannelBase(a.Credentials), "configured": snap != nil && snap.List.Kind == "configured",
			"groups": members, "mappings": mappings, "routing": a.RoutePreference.Effective(), "cooling_models": cooling,
		}
		if a.CooldownUntil > now {
			row["cooldown_until"] = a.CooldownUntil
		}
		rows = append(rows, row)
	}
	writeJSON(w, 200, map[string]any{"channels": rows, "groups": options, "revision": snapshot.Revision, "names": names})
}

// The draft stays in the editor. Preview is an explicitly requested directory
// read only and cannot leave an account behind if the editor closes.
func (s *Server) handleChannelPreview(w http.ResponseWriter, r *http.Request) {
	c := s.channelConfigurator(w)
	if c == nil {
		return
	}
	if r.Method != http.MethodPost {
		writeErr(w, 405, "仅支持 POST", "invalid_request_error")
		return
	}
	var in accounts.ChannelInput
	if !decodeUserBodyLimit(w, r, &in, 12<<10) {
		return
	}
	a, err := accounts.NewChannelDraft(c, in)
	if err != nil {
		writeErr(w, 400, "请核对渠道名称、地址和密钥", "invalid_request_error")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	models, err := c.Models(ctx, a.Credentials)
	if err != nil {
		writeErr(w, 502, "无法读取模型目录，请核对密钥或手动填写型号", "upstream_error")
		return
	}
	ids := make([]string, 0, len(models))
	for _, m := range models {
		ids = append(ids, m.UpstreamID)
	}
	writeJSON(w, 200, map[string]any{"models": ids})
}

// Like admin model probes this costs the provider account, not a user's
// wallet. Use one bound attempt without prompt overrides, fallback or retries.
func (s *Server) handleChannelTest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		writeErr(w, 405, "仅支持 POST", "invalid_request_error")
		return
	}
	var in struct {
		ID      string `json:"id"`
		Model   string `json:"model"`
		Confirm bool   `json:"confirm"`
	}
	if !decodeUserBodyLimit(w, r, &in, 4096) {
		return
	}
	if !in.Confirm || in.ID == "" || in.Model == "" {
		writeErr(w, 400, "请确认测试渠道和型号", "invalid_request_error")
		return
	}
	run, err := s.Catalog.BeginProbe()
	if err != nil {
		writeErr(w, 409, "已有测活任务在运行，请稍后重试", "conflict")
		return
	}
	defer run.Close()
	a := s.Store.Account(in.ID)
	m := s.Store.PublishedModels()[provider.ModelID(provider.Custom, in.ID, in.Model)]
	if a == nil || a.ProviderID() != provider.Custom || !a.Enabled || a.Paused || a.Scope != in.ID || !m.SyncedOwners[in.ID] || m.UpstreamID != in.Model {
		writeErr(w, 409, "渠道已停用或型号已移除", "conflict")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	start := time.Now()
	session, err := s.providerAttempt(ctx, a, m)
	if err == nil {
		body, _ := json.Marshal(map[string]any{"model": m.ID, "messages": []map[string]string{{"role": "user", "content": "Reply OK."}}, "max_tokens": 16})
		var reply []byte
		reply, err = s.Completions.CompleteStream(ctx, session, m.ID, body, gateway.Observer{Observe: func() {}, Usage: captureUsage})
		if err == nil {
			var result struct {
				Choices []struct {
					Message struct {
						Content string `json:"content"`
					} `json:"message"`
				} `json:"choices"`
			}
			if json.Unmarshal(reply, &result) != nil || len(result.Choices) == 0 || strings.TrimSpace(result.Choices[0].Message.Content) == "" {
				writeErr(w, 502, "测试未收到有效文本回复", "upstream_error")
				return
			}
			writeJSON(w, 200, map[string]any{"duration_ms": time.Since(start).Milliseconds()})
			return
		}
	}
	if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		writeErr(w, 504, "测试超时，请先核实用量", "timeout")
		return
	}
	writeErr(w, 502, "对话测试失败，请检查模型权限、密钥和接口格式", "upstream_error")
}

func (s *Server) handleChannelRouting(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "仅支持 POST", "invalid_request_error")
		return
	}
	var in struct {
		ID       string          `json:"id"`
		Expected json.RawMessage `json:"expected"`
		Routing  json.RawMessage `json:"routing"`
	}
	if !decodeUserBodyLimit(w, r, &in, 4096) {
		return
	}
	var expected, next config.RoutePreference
	if in.ID == "" || config.StrictModelJSON(in.Expected, &expected, "priority", "weight") != nil || config.StrictModelJSON(in.Routing, &next, "priority", "weight") != nil {
		writeErr(w, 400, "请提供渠道和完整的调度设置", "invalid_request_error")
		return
	}
	if err := s.Store.SetChannelRouting(in.ID, expected, next); err != nil {
		writeModelError(w, err, 500)
		return
	}
	writeJSON(w, 200, next)
}
