package server

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/catalog"
	"codearts2api/internal/provider"
)

// Keep manual sources out of the builtin registry and automatic presets.
func (s *Server) adminModels() []provider.Model {
	models := s.Reg.List(s.Store.Settings().ModelAliases)
	var extra []provider.Model
	for _, m := range s.Store.PublishedModels() {
		if m.Provider == provider.Custom && m.ID != "" {
			extra = append(extra, m)
		}
	}
	slices.SortFunc(extra, func(a, b provider.Model) int { return strings.Compare(a.ID, b.ID) })
	return append(models, extra...)
}

func (s *Server) handleChannel(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		writeErr(w, 405, "仅支持 POST", "invalid_request_error")
		return
	}
	var input struct {
		accounts.ChannelInput
		SkipDiscovery bool `json:"skip_discovery"`
	}
	if !decodeUserBodyLimit(w, r, &input, 12<<10) {
		return
	}
	var channel accounts.ChannelAdapter
	if s.Providers != nil {
		adapter, _ := s.Providers.Get(provider.Custom)
		channel, _ = adapter.(accounts.ChannelAdapter)
	}
	if channel == nil {
		writeErr(w, 503, "自定义渠道尚未就绪", "server_error")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if input.ID != "" {
		release, err := s.modelSyncLocks.Acquire(ctx, input.ID)
		if err != nil {
			writeErr(w, 408, "等待渠道操作超时", "timeout")
			return
		}
		defer release()
	}
	if input.SkipDiscovery {
		_, saved := s.Store.ModelSyncTarget(input.ID)
		if saved == nil || saved.List.Kind != "configured" || saved.List.Provider != provider.Custom {
			writeErr(w, 409, "仅已配置型号的渠道可以跳过目录检查", "conflict")
			return
		}
		if err := accounts.RotateConfiguredKey(s.Store, channel, input.ChannelInput); err != nil {
			writeChannelError(w, err)
			return
		}
		s.modelPreviews.Delete(input.ID)
		writeJSON(w, 200, map[string]any{"account_id": input.ID})
		return
	}
	a, rows, err := accounts.SaveChannel(ctx, s.Store, channel, input.ChannelInput)
	if err != nil {
		writeChannelError(w, err)
		return
	}
	if input.ID != "" {
		s.modelPreviews.Delete(a.ID)
		writeJSON(w, 200, map[string]any{"account_id": a.ID})
		return
	}
	target, old := s.Store.ModelSyncTarget(a.ID)
	// The account is visible after commit. Another administrator can already
	// have changed its key or catalog. Never bind old rows to a newer target.
	if current := s.Store.Account(a.ID); current == nil || old != nil || !bytes.Equal(current.Credentials, a.Credentials) {
		writeJSON(w, 200, map[string]any{"account_id": a.ID})
		return
	}
	s.prepareAccountModels(w, r, a.ID, "preview", target, old, catalog.AccountObservation(a, rows))
}

func writeChannelError(w http.ResponseWriter, err error) {
	var p *provider.Error
	switch {
	case errors.As(err, &p) && p.Status == 400:
		writeErr(w, 400, p.Message, "invalid_request_error")
	case errors.As(err, &p) && p.Status == 409:
		writeErr(w, 409, p.Message, "conflict")
	case errors.Is(err, accounts.ErrChannelSave):
		writeErr(w, 500, accounts.ErrChannelSave.Error(), "server_error")
	case errors.As(err, &p) && (p.Status == 401 || p.Status == 403):
		writeErr(w, 502, "上游拒绝目录访问，请核对密钥和权限", "upstream_error")
	case errors.Is(err, context.DeadlineExceeded):
		writeErr(w, 504, "检查渠道超时", "timeout")
	default:
		writeErr(w, 502, "无法读取模型目录，请检查公网地址、证书及接口格式", "upstream_error")
	}
}
