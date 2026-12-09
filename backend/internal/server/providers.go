package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"codearts2api/internal/accounts"
	"codearts2api/internal/catalog"
	"codearts2api/internal/config"
	"codearts2api/internal/gateway"
	"codearts2api/internal/provider"
	"codearts2api/internal/registry"
	"codearts2api/internal/upstream"
)

func (s *Server) providerCredentials(ctx context.Context, acct *accounts.Account) (provider.Adapter, json.RawMessage, error) {
	if s.Providers == nil {
		return nil, nil, fmt.Errorf("上游适配器未初始化")
	}
	adapter, ok := s.Providers.Get(acct.ProviderID())
	if !ok {
		return nil, nil, fmt.Errorf("上游尚未接入")
	}
	raw, err := s.ProviderCredentials.Resolve(ctx, acct.ID, adapter)
	if err != nil {
		return nil, nil, err
	}
	return adapter, raw, nil
}
func (s *Server) providerAttempt(ctx context.Context, acct *accounts.Account, model registry.Model) (upstream.StreamSession, error) {
	startAttempt(ctx, acct, model.ID)
	adapter, raw, err := s.providerCredentials(ctx, acct)
	if err != nil {
		return upstream.StreamSession{}, err
	}
	session, _ := ctx.Value(routingSessionKey{}).(string)
	streamer, ok := adapter.(provider.Streaming)
	if !ok {
		return upstream.StreamSession{}, fmt.Errorf("该平台不是聊天接口")
	}
	inbound := provider.ChatProtocol
	switch requestProtocol(ctx) {
	case "messages":
		inbound = provider.MessagesProtocol
	case "responses":
		inbound = provider.ResponsesProtocol
	}
	efforts, field := s.sourceReasoning(ctx, model)
	return upstream.BindStream(streamer, raw, session, requestID(ctx)).WithModel(model).WithReasoning(efforts, field).WithProtocol(inbound), nil
}

func (s *Server) sourceReasoning(ctx context.Context, model registry.Model) ([]string, string) {
	var policy config.ModelPolicy
	if s.Store != nil {
		policy, _ = s.Store.ModelPolicy(model.ID)
		if plan := mappedPlan(ctx); plan != nil && plan.Selection.ID != "" {
			if override, ok := s.Store.ModelPolicy(config.UnifiedPolicyKey(plan.Selection.ID)); ok && override.DeclaredEffortLevels != "" {
				policy = override
			}
		}
	}
	var efforts []string
	if cap := catalog.SourceReasoning(model, policy); cap != nil {
		efforts = cap.Controls[provider.ChatProtocol].EffortLevels
	}
	return efforts, declaredReasoningField(model)
}

func declaredReasoningField(model registry.Model) string {
	if model.Reasoning == nil {
		return ""
	}
	ctrl, ok := model.Reasoning.Controls[provider.ChatProtocol]
	if !ok || ctrl.Evidence.Kind != "upstream_declared" {
		return ""
	}
	switch ctrl.Evidence.Reference {
	case provider.KiroOutputConfigEffortRef:
		return provider.ReasoningFieldOutputConfig
	case provider.KiroReasoningEffortRef:
		return provider.ReasoningFieldReasoning
	default:
		return ""
	}
}

func (s *Server) chatProvider(ctx context.Context, acct *accounts.Account, model registry.Model, body []byte) ([]byte, error) {
	session, err := s.providerAttempt(ctx, acct, model)
	if err != nil {
		return nil, err
	}
	var result []byte
	err = s.runRequestPolicy(ctx, acct, model, body, func(prepared []byte, observe func()) error {
		var callErr error
		captureReasoningEncoding(ctx, model.ID)
		result, callErr = s.Completions.CompleteStream(ctx, session, model.ID, prepared, gateway.Observer{Observe: observe, Usage: captureUsage})
		return callErr
	})
	return result, err
}

func (s *Server) streamProvider(ctx context.Context, acct *accounts.Account, model registry.Model, body []byte, onChunk func([]byte) error) error {
	session, err := s.providerAttempt(ctx, acct, model)
	if err != nil {
		return err
	}
	return s.runRequestPolicy(ctx, acct, model, body, func(prepared []byte, observe func()) error {
		captureReasoningEncoding(ctx, model.ID)
		return s.Completions.Stream(ctx, withStreamIdle(ctx, session), model.ID, prepared, gateway.Observer{Observe: observe, Usage: captureUsage}, onChunk)
	})
}
func (s *Server) providerDescriptors() []provider.Descriptor {
	out := []provider.Descriptor{{ID: "codearts", Name: "华为云码道", Available: true, Login: true, Scopes: []string{"cn"}}}
	if s.Providers != nil {
		out = append(out, s.Providers.List()...)
		if _, ok := s.Providers.Get("trae"); ok {
			return out
		}
	}
	return append(out, provider.Descriptor{ID: "trae", Name: "Trae CN / SOLO", Available: false, Reason: "当前服务未加载 Trae 适配器"})
}
func (s *Server) handleProviders(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		writeErr(w, 405, "仅支持 GET", "invalid_request_error")
		return
	}
	writeJSON(w, 200, map[string]any{"providers": s.providerDescriptors()})
}
func (s *Server) providerAccountError(ctx context.Context, acct *accounts.Account, model string, err error) bool {
	var p *provider.Error
	if !errors.As(err, &p) {
		return false
	}
	if p.ContentBlocked {
		return true
	}
	if p.AccountFault {
		until := s.Store.MarkAccountResultUntil(acct.ID, false, p.Error())
		s.logCooldown(ctx, "account_cooldown", eventSource{acct.ProviderID(), acct.ID, model}, err, until)
		until = s.Store.CooldownAccount(acct.ID, p.Error(), s.Store.Settings().Pool.BreakerCooldownSec)
		s.logCooldown(ctx, "account_cooldown", eventSource{acct.ProviderID(), acct.ID, model}, err, until)
	} else if p.Status == 429 || p.Status >= 500 || p.Status == 404 {
		cooldown := s.Store.Settings().Pool.RateCooldownSec
		if p.RetryAt == 0 && acct.ProviderID() == provider.WorkBuddy && workBuddyTransientStatus(p.Status) {
			cooldown = min(cooldown, 5)
		}
		if acct.ProviderID() == provider.Kiro && p.Status == 502 && (p.Code == "kiro_invalid_stream" || p.Code == "kiro_invalid_state") {
			until := s.Store.MarkModelStreamCooldown(acct.ID, model, p.Error(), cooldown)
			s.logCooldown(ctx, "model_cooldown", eventSource{acct.ProviderID(), acct.ID, model}, err, until)
		} else {
			until := s.Store.MarkModelFailure(acct.ID, model, p.Error(), cooldown, p.RetryAt, p.Status == 429)
			s.logCooldown(ctx, "model_cooldown", eventSource{acct.ProviderID(), acct.ID, model}, err, until)
		}
	}

	return true
}
