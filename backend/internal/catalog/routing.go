package catalog

import (
	"errors"
	"fmt"
	"strings"

	"codearts2api/internal/access"
	"codearts2api/internal/accounts"
	"codearts2api/internal/config"
	"codearts2api/internal/provider"
)

// RoutingStore supplies current read-only permission/account projections.
type RoutingStore interface {
	Accounts() []*accounts.Account
	AccessScope(string) (access.AccessScope, error)
	Settings() config.Settings
}
type RoutingDirectory interface {
	Resolve(string, map[string]string) (provider.Model, bool)
	ResolveRaw(string) (provider.Model, bool)
	List(map[string]string) []provider.Model
}

// Routing borrows the existing directory and current permission snapshots. It
// never admits requests, selects accounts, stores plans, or caches permissions.
type Routing struct {
	store     RoutingStore
	directory RoutingDirectory
}

func NewRouting(st RoutingStore, directory RoutingDirectory) *Routing {
	if p, ok := st.(publishedStore); ok {
		directory = publishedDirectory{directory, p}
	}
	return &Routing{store: st, directory: directory}
}

// ModelPlan belongs to one request. Only its candidate IDs may be narrowed for
// protocol capability checks; atomic selection and reauthorization stay in Store.
type ModelPlan struct {
	policies  map[string]config.ModelPolicy
	Selection access.UnifiedSelection
	Public    string
	Models    map[string]provider.Model
	IDs       []string
}

func ModelProvider(m provider.Model) string {
	if m.Provider == "" {
		return provider.CodeArts
	}
	return m.Provider
}
func GroupDenied() error {
	return config.ModelFailure(403, "model_permission_denied", "当前 API Key 的分组不允许调用此模型或没有对应账号")
}

// ScopeDenied preserves the recovery reason for an orphaned key.
func ScopeDenied(err error) error {
	if errors.Is(err, access.ErrGroupUnavailable) {
		return config.ModelFailure(403, "group_unavailable", access.ErrGroupUnavailable.Error())
	}
	return GroupDenied()
}
func ScopeAllows(scope access.AccessScope, list []*accounts.Account, model provider.Model) bool {
	// Raw names (including aliases) cannot carry a fixed unified grant.
	if ModelProvider(model) == provider.Custom {
		return false
	}
	if !scope.Restricted && model.SyncedOwners == nil {
		return true
	}
	if !scope.AllowsModel(model.ID) {
		return false
	}
	for _, a := range list {
		if (!scope.Restricted || scope.AccountIDs[a.ID]) && (model.SyncedOwners == nil || model.SyncedOwners[a.ID]) && a.Enabled && a.ProviderID() == ModelProvider(model) && (a.ProviderID() == provider.CodeArts || a.Scope == model.Scope) {
			return true
		}
	}
	return false
}
func PublicMappingModel(name string) provider.Model {
	return provider.Model{ID: name, Name: name, Provider: "group", Source: "mapping"}
}

func (p *ModelPlan) PublicModel() (m provider.Model) {
	m = PublicMappingModel(p.Public)
	m.Reasoning = p.reasoningCapability()
	defer func() {
		m.NativeModel = p.nativeContract()
		if p.Selection.ID != "" && m.ImageInput == "supported" {
			// The source filter has already verified any platform vision enhancement.
			image := m.ImageInput
			m = constrainNative(m, m.NativeModel)
			m.ImageInput = image
		} else {
			m = constrainNative(m, m.NativeModel)
		}
	}()
	if p.Selection.ID != "" {
		m.Provider = "unified"
		// A default budget must fit every authorized source with a known bound.
		for _, id := range p.IDs {
			if limit := p.Models[id].MaxOutput; limit > 0 && (m.MaxOutput == 0 || limit < m.MaxOutput) {
				m.MaxOutput = limit
			}
		}
		m.ImageInput = p.availableCapability(func(model provider.Model) string { return model.ImageInput })
		if m.ImageInput == "" {
			for _, id := range p.IDs {
				if mayForwardImage(p.sourceCapabilities(p.Models[id])) {
					m.ImagePassthrough = true
					break
				}
			}
		}
		m.ToolCalling = p.availableCapability(func(model provider.Model) string { return model.ToolCalling })
		return m
	}
	if len(p.IDs) > 0 {
		m.ToolCalling = "supported"
		for _, id := range p.IDs {
			if p.sourceCapabilities(p.Models[id]).ToolCalling == "unsupported" {
				m.ToolCalling = "unsupported"
				break
			}
			if p.sourceCapabilities(p.Models[id]).ToolCalling != "supported" {
				m.ToolCalling = ""
			}
		}
	}
	if len(p.IDs) == 0 {
		return m
	}
	all := true
	for _, id := range p.IDs {
		if p.sourceCapabilities(p.Models[id]).ImageInput == "unsupported" {
			m.ImageInput = "unsupported"
			return m
		}
		if p.sourceCapabilities(p.Models[id]).ImageInput != "supported" {
			all = false
		}
	}
	if all {
		m.ImageInput = "supported"
	}
	return m
}

// Availability is advertised over authorized configured sources. The request
// filter still requires one source satisfying every requested capability.
func (p *ModelPlan) availableCapability(get func(provider.Model) string) string {
	if len(p.IDs) == 0 {
		return ""
	}
	unknown := false
	for _, id := range p.IDs {
		switch get(p.sourceCapabilities(p.Models[id])) {
		case "supported":
			return "supported"
		case "unsupported":
		default:
			unknown = true
		}
	}
	if unknown {
		return ""
	}
	return "unsupported"
}

func (s *Routing) MappingPlan(scope access.AccessScope, name string) *ModelPlan {
	sources, found := scope.Mapping(name)
	if !found {
		return nil
	}
	plan := &ModelPlan{Public: name, Models: map[string]provider.Model{}}
	list := s.store.Accounts()
	for _, id := range sources {
		if m, ok := s.directory.ResolveRaw(id); ok && !sourceIdentityChanged(name, m) && ScopeAllows(scope, list, m) {
			plan.Models[m.ID] = m
			plan.IDs = append(plan.IDs, m.ID)
		}
	}
	return plan
}
func (s *Routing) AvailableModelIDs(settings config.Settings) []string {
	list := s.directory.List(settings.ModelAliases)
	ids := make([]string, 0, len(list))
	for _, m := range list {
		ids = append(ids, m.ID)
	}
	return ids
}
func (s *Routing) ResolveDefault(settings config.Settings, requested string) (provider.Model, error) {
	name := strings.TrimSpace(requested)
	if settings.ForceModel != "" {
		name = settings.ForceModel
	}
	if name == "" {
		name = settings.DefaultModel
	}
	m, ok := s.directory.Resolve(name, settings.ModelAliases)
	if !ok {
		return provider.Model{}, &provider.ModelNotFound{Name: name, Available: s.AvailableModelIDs(settings)}
	}
	if strings.Contains(requested, "/") {
		p, scope, _ := provider.ParseModel(requested)
		if p != ModelProvider(m) || scope != m.Scope {
			return provider.Model{}, &provider.Error{Status: 400, Message: "模型别名或强制模型指向其他上游/地区，请检查模型设置"}
		}
	}
	return reviewedSourceCapabilities(m), nil
}
func (s *Routing) ResolveMapped(settings config.Settings, scope access.AccessScope, requested string) (provider.Model, *ModelPlan, error) {
	if settings.ForceModel != "" {
		return provider.Model{}, nil, &provider.Error{Status: 400, Message: "分组统一模型与强制模型不能同时使用"}
	}
	name := strings.TrimSpace(requested)
	if name == "" {
		name = scope.DefaultModel
		if name == "" {
			name = settings.DefaultModel
		}
	}
	if !scope.Callable(name) {
		return provider.Model{}, nil, GroupDenied()
	}
	if strings.Contains(name, "/") {
		m, ok := s.directory.ResolveRaw(name)
		if !ok {
			return provider.Model{}, nil, &provider.ModelNotFound{Name: name}
		}
		if !ScopeAllows(scope, s.store.Accounts(), m) {
			return provider.Model{}, nil, GroupDenied()
		}
		return reviewedSourceCapabilities(m), nil, nil
	}
	plan := s.MappingPlan(scope, name)
	if plan == nil {
		return provider.Model{}, nil, &provider.ModelNotFound{Name: name}
	}
	if len(plan.IDs) == 0 {
		return provider.Model{}, nil, fmt.Errorf("%w：统一模型没有可用来源", accounts.ErrNoAccount)
	}
	return plan.PublicModel(), plan, nil
}
func (s *Routing) VisibleModels(key string) ([]provider.Model, error) {
	scope, err := s.store.AccessScope(key)
	if err != nil {
		return nil, ScopeDenied(err)
	}
	return s.ModelsForScope(scope), nil
}

// ModelsForScope renders an already-authorized scope without acquiring a lease
// or minting an internal key. It is also used by the authenticated user console.
func (s *Routing) ModelsForScope(scope access.AccessScope) []provider.Model {
	if st, ok := s.store.(UnifiedRoutingStore); ok {
		return s.unifiedModelsForScope(st.UnifiedSnapshot(), scope)
	}
	settings := s.store.Settings()
	list := s.store.Accounts()
	out := []provider.Model{}
	listingScope := scope
	listingScope.ModelRules = nil
	if len(scope.ModelMappings) > 0 {
		for _, mapping := range scope.ModelMappings {
			if !scope.Visible(mapping.Name, true) {
				continue
			}
			plan := s.MappingPlan(listingScope, mapping.Name)
			if len(plan.IDs) > 0 {
				out = append(out, plan.PublicModel())
			}
		}
	}

	for _, m := range s.directory.List(settings.ModelAliases) {
		resolved, ok := s.directory.Resolve(m.ID, settings.ModelAliases)
		if ok && scope.Visible(m.ID, len(scope.ModelMappings) == 0) && ScopeAllows(listingScope, list, resolved) {
			if len(scope.ModelMappings) > 0 && ModelProvider(resolved) == provider.CodeArts {
				m.ID = "codearts/" + resolved.ID
				m.Source = resolved.Source
			}
			out = append(out, reviewedSourceCapabilities(m))
		}
	}
	return out
}
func (s *Routing) Resolve(key string, settings config.Settings, requested string) (provider.Model, *ModelPlan, error) {
	scope, err := s.store.AccessScope(key)
	if err != nil {
		return provider.Model{}, nil, ScopeDenied(err)
	}
	if st, ok := s.store.(UnifiedRoutingStore); ok {
		return s.resolveUnified(st.UnifiedSnapshot(), scope, settings, requested)
	}
	if len(scope.ModelMappings) > 0 {
		return s.ResolveMapped(settings, scope, requested)
	}
	effective := requested
	if settings.ForceModel == "" && strings.TrimSpace(effective) == "" && scope.DefaultModel != "" {
		effective = scope.DefaultModel
	}
	if effective != "" && !scope.Callable(effective) {
		return provider.Model{}, nil, GroupDenied()
	}
	m, err := s.ResolveDefault(settings, effective)
	if err != nil {
		var missing *provider.ModelNotFound
		if scope.Restricted && errors.As(err, &missing) {
			list, _ := s.VisibleModels(key)
			ids := []string{}
			for _, m := range list {
				ids = append(ids, m.ID)
			}
			return provider.Model{}, nil, &provider.ModelNotFound{Name: requested, Available: ids}
		}
		return provider.Model{}, nil, err
	}
	if !ScopeAllows(scope, s.store.Accounts(), m) {
		return provider.Model{}, nil, GroupDenied()
	}
	return m, nil, nil
}

// Check rereads permissions at the original budget/admission boundary. Fallback
// permission is evaluated lazily, only for a live mapping lacking this source.
func (s *Routing) Check(key, model string, search bool, plan *ModelPlan, fallback func() bool) error {
	scope, err := s.store.AccessScope(key)
	if err != nil {
		return ScopeDenied(err)
	}
	if plan != nil && plan.Selection.ID != "" && !search {
		return s.checkUnified(scope, model, plan)
	}
	if strings.HasPrefix(model, provider.Custom+"/") {
		return GroupDenied()
	}
	if !scope.Restricted {
		return nil
	}
	if search {
		target, _, err := ResolveSearchTarget(s.store.Settings(), model)
		if err != nil || target.ID != model || !ScopeAllows(scope, s.store.Accounts(), target) {
			return GroupDenied()
		}
		return nil
	}
	if plan != nil {
		sources, found := scope.Mapping(plan.Public)
		allowed := false
		for _, id := range sources {
			if id == model {
				allowed = true
			}
		}
		if !found || !scope.Callable(plan.Public) || (!allowed && !fallback()) {
			return GroupDenied()
		}
	}
	m, ok := s.directory.Resolve(model, s.store.Settings().ModelAliases)
	if !ok || !ScopeAllows(scope, s.store.Accounts(), m) {
		return GroupDenied()
	}
	return nil
}
func (p *ModelPlan) Selected(id, platform string) (provider.Model, error) {
	actual, ok := p.Models[id]
	if !ok || ModelProvider(actual) != platform {
		return provider.Model{}, fmt.Errorf("统一模型未选定合法上游")
	}
	return actual, nil
}
func (p *ModelPlan) FilterMessages(thinking bool) error {
	if p == nil || !thinking {
		return nil
	}
	ids := make([]string, 0, len(p.IDs))
	for _, id := range p.IDs {
		if ModelProvider(p.Models[id]) != provider.Trae {
			ids = append(ids, id)
		}
	}
	p.IDs = ids
	if len(ids) == 0 {
		if p.Selection.ID != "" {
			return config.ModelFailure(400, "model_capability_unavailable", "此统一模型没有支持 Messages thinking 控制的来源")
		}
		return &provider.Error{Status: 400, Message: "此统一模型没有支持 Messages thinking 控制的来源"}
	}
	return nil
}

func (p *ModelPlan) FilterResponsesSearch() error {
	if p == nil {
		return nil
	}
	ids := p.IDs[:0]
	for _, id := range p.IDs {
		switch ModelProvider(p.Models[id]) {
		case provider.ChatGPT, provider.Grok:
			ids = append(ids, id)
		}
	}
	p.IDs = ids
	if len(ids) == 0 {
		return config.ModelFailure(400, "model_capability_unavailable", "此统一模型没有原生 Responses 网页搜索来源")
	}
	return nil
}

// FilterProvider narrows this request's authorized candidates when a native
// protocol feature cannot be represented by the other providers. Admission
// still rechecks the selected raw model and account under the Store lock.
func (p *ModelPlan) FilterProvider(platform string) error {
	if p == nil {
		return nil
	}
	ids := make([]string, 0, len(p.IDs))
	for _, id := range p.IDs {
		if ModelProvider(p.Models[id]) == platform {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		if p.Selection.ID != "" {
			return config.ModelFailure(400, "model_capability_unavailable", "此统一模型没有支持原生 Messages 思考与签名的来源")
		}
		return &provider.Error{Status: 400, Message: "此统一模型没有支持原生 Messages 思考与签名的来源"}
	}
	p.IDs = ids
	return nil
}
func (s *Routing) ModelPolicy(key string, model provider.Model, policies *config.ModelPolicies) (config.ModelPolicy, bool) {
	if st, ok := s.store.(UnifiedRoutingStore); ok && model.Source == "mapping" {
		scope, err := s.store.AccessScope(key)
		if err != nil {
			return config.ModelPolicy{}, false
		}
		return s.unifiedPolicy(st.UnifiedSnapshot(), scope, model.ID, policies)
	}
	if model.Source != "mapping" {
		return policies.For(model)
	}
	scope, err := s.store.AccessScope(key)
	if err != nil {
		return config.ModelPolicy{}, false
	}
	plan := s.MappingPlan(scope, model.ID)
	if plan == nil || len(plan.IDs) == 0 {
		return config.ModelPolicy{}, false
	}
	return config.CommonModelPolicy(plan.IDs, func(id string) (config.ModelPolicy, bool) { return policies.For(plan.Models[id]) })
}

// ClientDefault is advisory and never participates in request model resolution.
func (s *Routing) ClientDefault(key string) string {
	scope, err := s.store.AccessScope(key)
	if err != nil {
		return ""
	}
	name := scope.ClientDefaultModel
	if name == "" || !scope.Callable(name) {
		return ""
	}
	list, err := s.VisibleModels(key)
	if err != nil {
		return ""
	}
	for _, m := range list {
		if m.ID == name {
			return name
		}
	}
	return ""
}

// CheckNative checks account/model permissions for a non-chat protocol without
// inserting its models into the chat directory or applying chat aliases.
func (s *Routing) CheckNative(key, model string) error {
	scope, err := s.store.AccessScope(key)
	if err != nil {
		return ScopeDenied(err)
	}
	platform, region, _ := provider.ParseModel(model)
	if !ScopeAllows(scope, s.store.Accounts(), provider.Model{ID: model, Provider: platform, Scope: region}) {
		return GroupDenied()
	}
	return nil
}
