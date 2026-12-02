// Package app assembles platform services and their persistence callbacks.
// Construction performs no upstream I/O and starts no background tasks.
package app

import (
	"fmt"
	"log"
	"time"

	"codearts2api/internal/access"
	"codearts2api/internal/accounts"
	"codearts2api/internal/antigravity"
	"codearts2api/internal/awsquick"
 "codearts2api/internal/bedrock"
	"codearts2api/internal/catalog"
	"codearts2api/internal/chatgpt"
	"codearts2api/internal/claude"
	"codearts2api/internal/cline"
	"codearts2api/internal/codearts"
	"codearts2api/internal/commandcode"
	"codearts2api/internal/config"
	"codearts2api/internal/deepseek"
	"codearts2api/internal/egress"
	"codearts2api/internal/gateway"
	"codearts2api/internal/gemini"
	"codearts2api/internal/grok"
	"codearts2api/internal/identitytransport"
	"codearts2api/internal/jobs"
	"codearts2api/internal/kimi"
	"codearts2api/internal/kiro"
	"codearts2api/internal/minimax"
	"codearts2api/internal/mobileclaw"
	"codearts2api/internal/officeace"
	"codearts2api/internal/opencode"
	"codearts2api/internal/provider"
	"codearts2api/internal/qoder"
	"codearts2api/internal/registry"
	"codearts2api/internal/server"
	"codearts2api/internal/storage"
	"codearts2api/internal/teleagent"
	"codearts2api/internal/trae"
	"codearts2api/internal/typesafe"
	codeartsup "codearts2api/internal/upstream/codearts"
	"codearts2api/internal/usage"
	"codearts2api/internal/vertex"
	"codearts2api/internal/websearch"
	"codearts2api/internal/workbuddy"
	"codearts2api/internal/zhipu"
)

func Build(st *storage.Store) (*server.Server, error) {
	if st == nil {
		return nil, fmt.Errorf("application store is required")
	}
	pool := new(egress.Pool)
	up := codearts.NewClient()
	adapters := provider.NewRegistry()
	for _, adapter := range []provider.Adapter{workbuddy.New(), trae.New(), qoder.New(), kiro.New(), chatgpt.New(), claude.New(), teleagent.New(), mobileclaw.New(), officeace.New(), deepseek.New(), zhipu.New(), kimi.New(), minimax.New(), gemini.New(), antigravity.New(), grok.New(), opencode.New(), commandcode.New(), cline.New(), typesafe.New(), awsquick.New(), bedrock.New(), vertex.New()} {
		if err := adapters.Register(adapter); err != nil {
			return nil, fmt.Errorf("register %s: %w", adapter.Describe().ID, err)
		}
	}
	credentials := codearts.NewManager(up)
	credentials.Egress = pool
	// Resolved accounts are snapshots. Publish refreshes through the existing
	// generation-checked store transaction so stale logins cannot overwrite them.
	credentials.Latest = st.Account
	credentials.Commit = st.CommitAccountSession
	credentials.Logf = log.Printf
	logins := codearts.NewLoginManager(up)
	models := registry.New()
	st.RestoreCatalogPartitions(func(platform, scope string, partition []provider.Model, _ time.Time) {
		models.ReplaceProvider(platform, scope, partition)
	})
	modelPolicies := config.NewModelPolicies(st, models, catalog.RecommendClientPolicy)
	credits := &accounts.Credits{}
	users := access.NewUsers(st, func() string { return st.Settings().AdminPassword }, func() string { return st.Settings().AdminEmail })
	catalogRuntime := catalog.NewRuntime(st, models, server.FetchPublicModelReferences)
	return server.New(st, server.Dependencies{Egress: pool,
		UnifiedModels: catalog.NewManagement(st, models, modelPolicies),
		Users:         users,
		Identity:      access.NewIdentity(st, users, &identitytransport.Client{}),
		Admission:     gateway.NewAdmission(st),
		Pricing:       usage.NewManagement(st),
		Welfare:       jobs.NewWelfare(st),
		Growth:        jobs.NewGrowth(st.Path()+".growth.json", credits.Invalidate),
		Credits:       credits, Rewards: jobs.NewRewards(st, credits.Invalidate, log.Printf),
		Catalog:       catalogRuntime,
		AccountProbes: accounts.NewProbes(st, catalogRuntime, log.Printf),
		ModelPolicies: modelPolicies,
		Routing:       catalog.NewRouting(st, models),
		Configuration: config.NewManagement(st, func(id string) (config.ModelRef, bool) {
			model, ok := models.Resolve(id, st.Settings().ModelAliases)
			platform := model.Provider
			if platform == "" {
				platform = provider.CodeArts
			}
			return config.ModelRef{ID: model.ID, Provider: platform, Scope: model.Scope}, ok
		}, log.Printf),
		AccessManagement: access.NewManagement(st, access.ModelResolver{
			Raw: func(id string) (string, bool) {
				model, ok := models.ResolveRaw(id)
				if !ok {
					// Search keeps its original ACL namespace; it is never a
					// concrete source in a unified model definition.
					target, _, err := catalog.ResolveSearchTarget(st.Settings(), id)
					if err == nil && target.ID == id {
						return id, true
					}
				}
				return model.ID, ok
			},
			Aliased: func(id string) (string, bool) {
				model, ok := models.Resolve(id, st.Settings().ModelAliases)
				return model.ID, ok
			},
		}, codearts.Mask, log.Printf),
		CodeArts: codeartsup.New(up), Completions: &gateway.Completions{MarkStreamOnly: models.MarkStreamOnly},
		Up: up, Cred: credentials, Logins: logins,
		Providers: adapters, Reg: models, Search: websearch.New(),
		AccountManagement: accounts.NewManagement(st, &codeartsup.AccountManagement{Manager: credentials, Options: func() codearts.ResolveOptions {
			settings := st.Settings()
			options := codearts.DefaultResolveOptions()
			options.LiveTTL = time.Duration(settings.LiveTTLSeconds) * time.Second
			options.AllowRefresh, options.WriteBack = settings.AutoRefresh, settings.WriteBackToIDE
			return options
		}}, credentials.Invalidate, log.Printf),
		BrowserLogins:       accounts.NewBrowserLogins(st, codeartsup.NewBrowserLogin(logins, up), codearts.RandomHex, func() int { return st.Settings().LoginPort }, credentials.Invalidate),
		ProviderLogins:      accounts.NewProviderLogins(st, codearts.RandomHex),
		ProviderCredentials: accounts.NewProviderCredentials(st, func() bool { return st.Settings().AutoRefresh }),
	}), nil
}
