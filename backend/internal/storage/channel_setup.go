package storage

import (
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"codearts2api/internal/access"
	"codearts2api/internal/accounts"
	"codearts2api/internal/config"
	"codearts2api/internal/provider"
)

type ChannelGroup struct {
	ID       string `json:"id"`
	Revision uint64 `json:"revision"`
}

// ChannelMember keeps one credential generation per account. All members of
// a batch share the chosen model names but have different source identities.
type ChannelMember struct {
	Account  *accounts.Account
	Snapshot *accounts.ModelSnapshot
}

// ConfigureChannel commits an entire batch. No network or draft
// credentials live in storage before the administrator commits the mappings.
func (s *Store) ConfigureChannel(members []ChannelMember, public []string, expected uint64, targets []ChannelGroup, newGroup string) (err error) {
	if len(members) == 0 || len(members) > 16 || len(public) == 0 || len(public) > 64 {
		return config.ModelFailure(400, "invalid_channel", "渠道或模型清单无效")
	}
	ids := make([]string, len(members))
	seenIDs := map[string]bool{}
	for i, member := range members {
		a, snapshot := member.Account, member.Snapshot
		if a == nil || a.ProviderID() != provider.Custom || a.ID == "" || a.ID != a.Scope || a.ID != a.ExternalID || seenIDs[a.ID] ||
			snapshot == nil || snapshot.List.AccountID != a.ID || snapshot.List.Provider != provider.Custom || snapshot.List.Scope != a.ID ||
			len(public) != len(snapshot.List.Models) || len(public) != len(snapshot.Published) {
			return config.ModelFailure(400, "invalid_channel", "渠道或模型清单无效")
		}
		ids[i], seenIDs[a.ID] = a.ID, true
	}
	newGroup = strings.TrimSpace(newGroup)
	if (len(targets) == 0) == (newGroup == "") || len(targets) > 128 || utf8.RuneCountInString(newGroup) > 80 || strings.IndexFunc(newGroup, unicode.IsControl) >= 0 {
		return config.ModelFailure(400, "invalid_group", "请选择已有分组或填写新分组名称")
	}
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.st
	if err = checkRevision(expected, st.ModelRoutingRevision); err != nil {
		return err
	}
	for _, old := range st.Accounts {
		if seenIDs[old.ID] || old.ProviderID() == provider.Custom && seenIDs[old.Scope] {
			return config.ModelFailure(409, "channel_conflict", "渠道标识冲突，请重试")
		}
	}
	// saveUnifiedModelLocked replaces both collections on mutation. Stage
	// everything else on private copies and publish the index after one write.
	models, policies, revision := st.UnifiedModels, st.ModelPolicies, st.ModelRoutingRevision
	groups, accountsBefore, snapshots := st.Groups, st.Accounts, st.accountModelSnapshots
	defer func() {
		if err != nil {
			st.UnifiedModels, st.ModelPolicies, st.ModelRoutingRevision = models, policies, revision
			st.Groups, st.Accounts, st.accountModelSnapshots = groups, accountsBefore, snapshots
		}
	}()
	grants := make([]access.UnifiedGrant, 0, len(public))
	for i, name := range public {
		raw := members[0].Snapshot.List.Models[i].ID
		sources := make([]config.ModelSource, len(members))
		fixed := make([]string, len(members))
		for k, member := range members {
			if m, ok := member.Snapshot.Published[raw]; !ok || m.ID != raw || member.Snapshot.List.Models[i].ID != raw {
				return config.ModelFailure(400, "invalid_channel", "模型清单不匹配")
			}
			fixed[k] = provider.ModelID(provider.Custom, ids[k], raw)
			sources[k] = config.ModelSource{ID: fixed[k], Enabled: true}
		}
		m, e := s.saveUnifiedModelLocked(config.UnifiedModel{Name: name, Enabled: true, Sources: sources}, nil, 0, st.ModelRoutingRevision, nil, false)
		if e != nil {
			return e
		}
		grants = append(grants, access.UnifiedGrant{ModelID: m.ID, Visible: true, Callable: true, SourceMode: "selected", SourceIDs: fixed})
	}
	st.Groups = slices.Clone(groups)
	if newGroup != "" {
		if len(groups) >= 128 {
			return config.ModelFailure(400, "invalid_group", "分组数量已达上限")
		}
		for _, g := range groups {
			if g.Name == newGroup {
				return config.ModelFailure(409, "group_conflict", "分组名称已存在")
			}
		}
		group := AccountGroup{ID: newGroupID(), Revision: 1, Name: newGroup, RawModelMode: "qualified_only", AccountIDs: ids, ModelIDs: []string{}, UnifiedModels: grants}
		if err = validateUnifiedGroup(group, st.UnifiedModels); err != nil {
			return err
		}
		st.Groups = append(st.Groups, group)
	}
	seen := map[string]bool{}
	for _, target := range targets {
		i := slices.IndexFunc(groups, func(g AccountGroup) bool { return g.ID == target.ID })
		if i < 0 || seen[target.ID] {
			return config.ModelFailure(409, "group_conflict", "所选分组已删除或重复")
		}
		seen[target.ID] = true
		g := cloneGroup(groups[i])
		if err = checkRevision(target.Revision, g.Revision); err != nil {
			return err
		}
		g.Revision, err = bumpRevision(g.Revision)
		if err != nil {
			return err
		}
		g.AccountIDs = append(g.AccountIDs, ids...)
		for _, grant := range grants {
			if g.AllowlistEnabled {
				g.ModelIDs = append(g.ModelIDs, grant.SourceIDs...)
			}
		}
		if len(g.AccountIDs) > 2048 || len(g.ModelIDs) > 2048 {
			return config.ModelFailure(400, "invalid_group", "分组条目过多")
		}
		g.UnifiedModels = append(g.UnifiedModels, access.CloneUnifiedGrants(grants)...)
		if err = validateUnifiedGroup(g, st.UnifiedModels); err != nil {
			return err
		}
		st.Groups[i] = g
	}
	st.Accounts = slices.Clone(accountsBefore)
	st.accountModelSnapshots = maps.Clone(snapshots)
	if st.accountModelSnapshots == nil {
		st.accountModelSnapshots = make(map[string]*accounts.ModelSnapshot)
	}
	for _, member := range members {
		s.upsertAccountLocked(member.Account)
		st.accountModelSnapshots[member.Account.ID] = member.Snapshot.Clone()
	}
	if err = s.saveGroupStateLocked(); err != nil {
		return config.ModelFailure(500, "channel_save_failed", "保存渠道失败，未应用任何修改")
	}
	s.rebuildPublishedLocked()
	return nil
}

// SetChannelRouting updates only the preference seen by the editor. Neither
// credential rotation nor an unrelated group edit can be overwritten.
func (s *Store) SetChannelRouting(id string, expected, next config.RoutePreference) error {
	if !expected.Valid() || !next.Valid() {
		return config.ModelFailure(400, "invalid_routing", "优先级范围为 -100 到 100，权重范围为 1 到 100")
	}
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.st.Accounts {
		if a.ID != id || a.ProviderID() != provider.Custom {
			continue
		}
		before := a.RoutePreference
		if before.Effective() != expected {
			return config.ModelFailure(409, "routing_changed", "渠道调度已变化，请刷新后重试")
		}
		if next == expected {
			return nil
		}
		if next == (config.RoutePreference{Weight: 1}) {
			next = config.RoutePreference{}
		}
		a.RoutePreference = next
		if err := s.saveGroupStateLocked(); err != nil {
			a.RoutePreference = before
			return config.ModelFailure(500, "channel_save_failed", "保存渠道失败，未应用任何修改")
		}
		return nil
	}
	return config.ModelFailure(404, "channel_missing", "渠道不存在")
}
