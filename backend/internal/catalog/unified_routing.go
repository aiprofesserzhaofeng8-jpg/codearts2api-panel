package catalog

import (
	"fmt"

	"codearts2api/internal/protocol"
	"strings"

	"codearts2api/internal/access"
	"codearts2api/internal/config"
	"codearts2api/internal/provider"
)

// Inspect content fields, not schemas or argument values; never rewrite input.
func (p *ModelPlan) FilterCapabilities(body []byte) error {
	if p == nil || (p.Selection.ID == "" && p.nativeContract() == nil) {
		return nil
	}
	requirements, err := protocol.InspectRequirements(body, string(provider.ChatProtocol))
	if err != nil {
		return config.ModelFailure(400, "model_capability_unavailable", err.Error())
	}
	return p.FilterRequirements(requirements)
}

func (p *ModelPlan) FilterRequirements(requirements protocol.Requirements) error {
	if p == nil || (p.Selection.ID == "" && p.nativeContract() == nil) {
		return nil
	}
	image, tool := requirements.Image, requirements.Tools
	if contract := p.nativeContract(); contract != nil {
		var blocked []string
		if image && contract.ImageInput == "unsupported" && (p.Selection.ID == "" || p.availableCapability(func(m provider.Model) string { return m.ImageInput }) != "supported") {
			blocked = append(blocked, "图片")
		}
		if tool && contract.ToolCalling == "unsupported" {
			blocked = append(blocked, "客户端工具")
		}
		if len(blocked) > 0 {
			return config.ModelFailure(400, "native_model_capability_unsupported", "此原生型号不支持"+strings.Join(blocked, "和")+"，请选择支持该能力的型号")
		}
	}
	if p.Selection.ID == "" {
		return nil // Preserve legacy source filtering; the native upper bound applies.
	}
	limit := requirements.MaxOutput
	ids := make([]string, 0, len(p.IDs))
	var imageOK, toolOK, limitOK, imageUnknown, toolUnknown bool
	for _, id := range p.IDs {
		m := p.sourceCapabilities(p.Models[id])
		hasImage, hasTools := m.ImageInput == "supported" || mayForwardImage(m), m.ToolCalling == "supported"
		if tool && requirements.StreamingFunctions && (m.ToolCalling == "" || m.ToolCalling == "unknown") {
			hasTools = forwardsClientFunctions(m)
		}
		fits := limit <= 0 || m.MaxOutput <= 0 || limit <= int64(m.MaxOutput)
		if (!image || hasImage) && (!tool || hasTools) && fits {
			ids = append(ids, id)
		}
		imageOK = imageOK || hasImage
		toolOK = toolOK || hasTools
		limitOK = limitOK || fits
		imageUnknown = imageUnknown || m.ImageInput != "supported" && m.ImageInput != "unsupported"
		toolUnknown = toolUnknown || m.ToolCalling != "supported" && m.ToolCalling != "unsupported"
	}
	count := len(p.IDs)
	p.IDs = ids
	if count == 0 {
		return config.ModelFailure(400, "model_capability_unavailable", "当前分组没有符合请求的候选来源")
	}
	if len(ids) == 0 {
		var required, causes []string
		record := func(name string, supported, unknown bool) {
			required = append(required, name)
			if !supported {
				if unknown {
					causes = append(causes, "没有来源声明支持"+name)
				} else {
					causes = append(causes, "所有候选来源均不支持"+name)
				}
			}
		}
		if image {
			record("图片", imageOK, imageUnknown)
		}
		if tool {
			record("客户端工具", toolOK, toolUnknown)
		}
		if limit > 0 {
			required = append(required, fmt.Sprintf("%d 个输出 token", limit))
			if !limitOK {
				causes = append(causes, fmt.Sprintf("请求的最大输出 %d token 超过各候选来源的上限", limit))
			}
		}
		if len(causes) == 0 {
			causes = append(causes, "没有单一来源同时满足"+strings.Join(required, "、"))
		}
		return config.ModelFailure(400, "model_capability_unavailable", "当前分组可用来源："+strings.Join(causes, "；"))
	}
	return nil
}

// Use the live catalog identity and the adapter's image transport when the
// upstream omitted modalities. Missing, text-only and specialized routes stay closed.
func mayForwardImage(m provider.Model) bool {
	if (m.ImageInput != "" && m.ImageInput != "unknown") || (m.Name == "" && m.Source == "" && m.UpstreamID == "") {
		return false
	}
	if purpose := sourcePurpose(m); purpose != "chat" && purpose != "auto" {
		return false
	}
	switch ModelProvider(m) {
	case provider.CodeArts, provider.WorkBuddy, provider.Kiro, provider.Qoder, provider.TeleAgent,
		provider.MobileClaw, provider.ChatGPT, provider.Claude, provider.Grok, provider.Bedrock,
		provider.Gemini, provider.Vertex, provider.Antigravity, provider.OpenCode, provider.CommandCode,
		provider.Cline, provider.Zhipu, provider.MiniMax, provider.Kimi, provider.DeepSeek, provider.OfficeAce, provider.Raccoon:
		return true
	}
	return false
}

// These streaming transports carry function declarations, structured calls and
// tool results. This is a routing decision only. Keep catalog evidence intact.
func forwardsClientFunctions(m provider.Model) bool {
	switch ModelProvider(m) {
	case provider.CodeArts, provider.WorkBuddy, provider.Trae, provider.Qoder,
		provider.Kiro, provider.TeleAgent, provider.MobileClaw, provider.OfficeAce, provider.Raccoon,
		provider.ChatGPT, provider.Claude, provider.Bedrock, provider.Grok,
		provider.DeepSeek, provider.Zhipu, provider.Kimi, provider.MiniMax,
		provider.OpenCode, provider.CommandCode, provider.Cline:
		return true
	}
	// Google signed tool turns require client-side metadata replay. AWS Quick
	// declares tool support per mode. Decision and unreviewed routes stay closed.
	return false
}

type UnifiedRoutingStore interface{ UnifiedSnapshot() config.UnifiedSnapshot }

func unifiedDenied() error {
	return config.ModelFailure(403, "model_permission_denied", "当前分组不允许调用此统一模型或来源")
}
func unifiedUnavailable() error {
	return config.ModelFailure(503, "model_sources_unavailable", "此统一模型暂无可用来源，请检查来源目录和账号状态")
}

func (s *Routing) buildUnifiedPlan(snapshot config.UnifiedSnapshot, scope access.AccessScope, m config.UnifiedModel, profile bool) (*ModelPlan, error) {
	grant, ok := scope.UnifiedGrant(m.ID)
	if !ok || !grant.Callable {
		return nil, unifiedDenied()
	}
	plan := &ModelPlan{policies: snapshot.Policies, Public: m.Name, Selection: access.UnifiedSelection{ID: m.ID, Revision: m.Revision, RoutingRevision: snapshot.Revision}, Models: map[string]provider.Model{}, IDs: []string{}}
	authorized := 0
	identityChanged := false
	for _, src := range m.Sources {
		if !scope.GrantsSource(grant, src.ID) || !scope.AllowsModel(config.RawSource(src.ID)) {
			continue
		}
		authorized++
		if !m.Enabled || !src.Enabled {
			continue
		}
		raw, ok := s.directory.ResolveRaw(src.ID)
		if ok && sourceIdentityChanged(m.Name, raw) {
			identityChanged = true
			if !profile {
				continue
			}
			ok = false
		}
		if !ok {
			if profile {
				id := config.RawSource(src.ID)
				plan.IDs = append(plan.IDs, id)
				platform, region, _ := provider.ParseModel(id)
				plan.Models[id] = provider.Model{ID: id, Provider: platform, Scope: region}
			}
			continue
		}
		plan.IDs = append(plan.IDs, raw.ID)
		plan.Models[raw.ID] = raw
	}
	if authorized == 0 {
		return nil, unifiedDenied()
	}
	if m.Enabled && !profile && len(plan.IDs) == 0 && identityChanged {
		return nil, config.ModelFailure(409, "model_source_identity_changed", "上游槽位的型号名称已变化，请核对统一模型来源；可直接使用平台服务入口")
	}
	if !m.Enabled || (!profile && len(plan.IDs) == 0) {
		return nil, unifiedUnavailable()
	}
	return plan, nil
}

func (s *Routing) resolveUnified(snapshot config.UnifiedSnapshot, scope access.AccessScope, settings config.Settings, requested string) (provider.Model, *ModelPlan, error) {
	return s.resolveUnifiedMode(snapshot, scope, settings, requested, false)
}

func (s *Routing) resolveUnifiedMode(snapshot config.UnifiedSnapshot, scope access.AccessScope, settings config.Settings, requested string, profile bool) (provider.Model, *ModelPlan, error) {
	name := strings.TrimSpace(requested)
	if settings.ForceModel != "" {
		if len(snapshot.Models) > 0 {
			return provider.Model{}, nil, config.ModelFailure(409, "model_name_conflict", "统一模型与强制型号不能同时使用")
		}
		name = settings.ForceModel
	}
	if name == "" {
		name = scope.DefaultModel
		if name == "" {
			name = settings.DefaultModel
		}
	}
	if !strings.Contains(name, "/") {
		for _, m := range snapshot.Models {
			if m.Name == name {
				if _, granted := scope.UnifiedGrant(m.ID); !granted && scope.RawModelMode == "legacy" {
					// Existing legacy groups keep their raw-name route until explicitly granted.
					if _, raw := s.directory.Resolve(name, settings.ModelAliases); raw {
						break
					}
				}
				plan, err := s.buildUnifiedPlan(snapshot, scope, m, profile)
				if err != nil {
					return provider.Model{}, nil, err
				}
				return plan.PublicModel(), plan, nil
			}
		}
		for _, m := range snapshot.Models {
			if strings.EqualFold(m.Name, name) {
				if _, granted := scope.UnifiedGrant(m.ID); !granted && scope.RawModelMode == "legacy" {
					if _, raw := s.directory.Resolve(name, settings.ModelAliases); raw {
						break
					}
				}
				return provider.Model{}, nil, &provider.ModelNotFound{Name: name}
			}
		}
		if scope.Restricted && scope.RawModelMode == "qualified_only" {
			return provider.Model{}, nil, &provider.ModelNotFound{Name: name}
		}
	}
	var raw provider.Model
	var ok bool
	if strings.Contains(name, "/") {
		raw, ok = s.directory.ResolveRaw(name)
	} else {
		raw, ok = s.directory.Resolve(name, settings.ModelAliases)
	}
	if !ok {
		return provider.Model{}, nil, &provider.ModelNotFound{Name: name}
	}
	if !scope.Callable(name) || !ScopeAllows(scope, s.store.Accounts(), raw) {
		return provider.Model{}, nil, GroupDenied()
	}
	return reviewedSourceCapabilities(raw), nil, nil
}

func (s *Routing) checkUnified(scope access.AccessScope, rawID string, plan *ModelPlan) error {
	st, ok := s.store.(UnifiedRoutingStore)
	if !ok {
		return unifiedDenied()
	}
	snapshot := st.UnifiedSnapshot()
	for _, m := range snapshot.Models {
		if m.ID != plan.Selection.ID {
			continue
		}
		grant, ok := scope.UnifiedGrant(m.ID)
		if !ok || !grant.Callable || !scope.GrantsSource(grant, config.CanonicalSource(rawID)) || !scope.AllowsModel(rawID) {
			return unifiedDenied()
		}
		if snapshot.Revision != plan.Selection.RoutingRevision || m.Revision != plan.Selection.Revision {
			return config.ModelFailure(409, "model_configuration_changed", "模型配置已变化，请重新提交请求")
		}
		if !m.Enabled {
			return unifiedUnavailable()
		}
		for _, src := range m.Sources {
			if config.RawSource(src.ID) == rawID && src.Enabled {
				return nil
			}
		}
		return unifiedUnavailable()
	}
	return unifiedDenied()
}
