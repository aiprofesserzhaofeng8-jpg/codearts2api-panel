package catalog

import (
	"strings"

	"codearts2api/internal/config"
	"codearts2api/internal/provider"
)

type UnifiedModelStore interface {
	UnifiedSnapshot() config.UnifiedSnapshot
	Settings() config.Settings
	SaveUnifiedModel(config.UnifiedModel, *config.ModelPolicy, uint64, uint64, map[string]config.ModelPolicy) (config.UnifiedModel, error)
	DeleteUnifiedModel(string, uint64, uint64) error
}
type Management struct {
	store     UnifiedModelStore
	directory RoutingDirectory
	policies  *config.ModelPolicies
}

func NewManagement(st UnifiedModelStore, dir RoutingDirectory, p *config.ModelPolicies) *Management {
	return &Management{st, dir, p}
}

// Explicit selection may use a saved channel snapshot. Automatic defaults
// continue to enumerate only the built-in directory.
func (m *Management) resolveSource(id string) (provider.Model, bool) {
	if strings.HasPrefix(id, provider.Custom+"/") {
		if st, ok := m.store.(publishedStore); ok {
			model := st.PublishedModels()[id]
			return model, model.ID != "" && model.Provider == provider.Custom
		}
		return provider.Model{}, false
	}
	return m.directory.ResolveRaw(id)
}

func (m *Management) Snapshot() config.UnifiedSnapshot { return m.store.UnifiedSnapshot() }
func (m *Management) Delete(id string, revision, routing uint64) error {
	return m.store.DeleteUnifiedModel(id, revision, routing)
}
func (m *Management) Save(model config.UnifiedModel, p *config.ModelPolicy, revision, routing uint64) (config.UnifiedModel, error) {
	snap := m.store.UnifiedSnapshot()
	old := map[string]bool{}
	for _, x := range snap.Models {
		if x.ID == model.ID {
			for _, s := range x.Sources {
				old[s.ID] = true
			}
		}
	}
	model = config.CloneUnifiedModel(model)
	policies := map[string]config.ModelPolicy{}
	for i, src := range model.Sources {
		raw, ok := m.resolveSource(src.ID)
		if !ok {
			if old[src.ID] {
				continue
			}
			return model, config.ModelFailure(400, "invalid_model_definition", "新来源不在当前目录")
		}
		model.Sources[i].ID = config.CanonicalSource(raw.ID)
		if m.policies != nil {
			if policy, ok := m.policies.For(raw); ok {
				policies[raw.ID] = policy
			}
		}
	}
	return m.store.SaveUnifiedModel(model, p, revision, routing, policies)
}
