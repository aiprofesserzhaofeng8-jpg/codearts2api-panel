package storage

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"codearts2api/internal/access"
	"codearts2api/internal/codearts"
	"codearts2api/internal/config"
)

// legacyDefaultModels 是已不存在的旧默认模型名。
//
// 免费权益通道下线后这些名字在上游一律报 4005，启动时把它们迁移到当前默认模型。
var legacyDefaultModels = map[string]bool{
	"glm-5.3-flash":          true,
	"deepseek-v4-flash-0731": true,
	"deepseek-v4-pro-0813":   true,
}

// DefaultSettings 返回默认设置。
func DefaultSettings() Settings {
	return Settings{
		CommonPrompt:      config.DefaultPromptSettings(),
		Pool:              DefaultPoolSettings(),
		WorkBuddy:         DefaultWorkBuddySettings(),
		CodeArts:          DefaultProviderSettings("codearts"),
		Trae:              DefaultProviderSettings("trae"),
		Qoder:             DefaultProviderSettings("qoder"),
		Kiro:              DefaultProviderSettings("kiro"),
		Claude:            DefaultProviderSettings("claude"),
		ChatGPT:           DefaultProviderSettings("chatgpt"),
		TeleAgent:         DefaultProviderSettings("teleagent"),
		MobileClaw:        DefaultProviderSettings("mobileclaw"),
		ModelAliases:      map[string]string{},
		DefaultModel:      codearts.DefaultModel,
		RequestTimeout:    1800,
		StreamIdleTimeout: 300,
		StreamKeepalive:   15,
		MaxRetries:        3,
		LogKeep:           500,
		// 默认仅放行本机来源；如需局域网访问，在控制台显式配置。
		CORSOrigin:        "",
		AutoRefresh:       true,
		AllowCreditModels: true,
		// 限流默认开启并给保守值：正常单客户端（串行对话 / 轻量 Agent 循环）
		// 用不到这个量级，失控时（循环重试 / 死循环）立刻生效。
		RateLimitEnabled:     true,
		RateLimitQPS:         5,
		RateLimitBurst:       10,
		RateLimitConcurrency: 8,
		AutoClaim:            true,
		ClaimAfterHour:       0,
		ClaimAfterMinute:     5,
		WriteBackToIDE:       true,
		LiveTTLSeconds:       10,
		PluginName:           codearts.PluginName,
		PluginVersion:        codearts.PluginVersion,
		IDEName:              codearts.IDEName,
		IDEVersion:           codearts.IDEVersion,
		Language:             "zh-cn",
	}
}

// Open 载入（或初始化）状态文件。
func Open(path string) (*Store, error) {
	return openState(path, false)
}
func openState(path string, allowMigration bool) (*Store, error) {
	if !allowMigration {
		if err := checkManagedModelMigration(path); err != nil {
			return nil, err
		}
		if _, err := os.Lstat(filepath.Join(filepath.Dir(path), migrationPending)); !os.IsNotExist(err) {
			return nil, fmt.Errorf("目录迁移未完成，拒绝启动")
		}
	}
	s := &Store{path: path, st: &State{Settings: DefaultSettings()}}
	migrated := false
	var intent string
	var searchReplayed bool
	raw, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err := json.Unmarshal(raw, &s.st); err != nil {
			return nil, fmt.Errorf("状态文件解析失败: %w", err)
		}
		migrated = s.st.Version != StateVersion
		if err := s.migrate(); err != nil {
			return nil, err
		}
		for _, u := range s.st.Users {
			if err := access.ValidateUserConcurrency(u.MaxConcurrency); err != nil {
				return nil, fmt.Errorf("用户并发配置无效: %w", err)
			}
		}
		if err := s.validateConsumers(); err != nil {
			return nil, fmt.Errorf("用户权益配置无效: %w", err)
		}
		s.applyDefaults()
		var checkpoint uint64
		if s.st.SearchSequence != nil {
			checkpoint = *s.st.SearchSequence
		}
		intent, err = s.openSearchJournal(migrated)
		if err != nil {
			return nil, err
		}
		searchReplayed = checkpoint != *s.st.SearchSequence
		s.searchBase.sequence = checkpoint
		s.usageBaseReady = true
		// 收紧已存在状态文件的权限：里面是 STS 凭据与 refresh_token。
		// 旧版本或手工拷贝来的文件可能是 0644，这里纠正一次（Windows 上只影响只读属性）。
		_ = os.Chmod(path, 0o600)
	case errors.Is(err, os.ErrNotExist):
		if err := checkSearchArtifactsAbsent(path); err != nil {
			return nil, err
		}
		s.enableSearchJournal(rand.Text())
		s.st.Egress.Revision = 1
		s.st.ExternalSearch.Revision = 1
		s.st.Version = StateVersion
		s.st.UnifiedModels = []config.UnifiedModel{}
		s.st.ModelRoutingRevision = 1
		s.st.Stats.StartedAt = time.Now().Unix()
	default:
		return nil, err
	}
	checkpoint := s.st.UsageSequence
	if err := s.replayUsageJournal(); err != nil {
		return nil, fmt.Errorf("恢复用量账本失败: %w", err)
	}
	if migrated || searchReplayed || s.st.UsageSequence != checkpoint || s.st.Settings.AdminPassword != "" {
		if err := s.Save(); err != nil {
			return nil, err
		}
	}
	if intent != "" {
		if err := syncUsageDirectory(filepath.Dir(path)); err != nil {
			return nil, err
		}
		if err := os.Remove(path + searchMigrationSuffix); err != nil {
			return nil, err
		}
		if err := syncUsageDirectory(filepath.Dir(path)); err != nil {
			return nil, err
		}
	}
	s.rebuildPublishedLocked()
	return s, nil
}

// migrate 把历史状态文件升级到 StateVersion。
//
// 目前只有 v0（加版本号之前）→ v1：结构未变，仅补上 version 字段。
// 以后改结构时在这里追加 case，保证老文件能平滑升级。
func (s *Store) migrate() error {
	if s.st.Version > StateVersion {
		return fmt.Errorf("状态文件版本 %d 高于本程序支持的 %d，请升级 codearts2api",
			s.st.Version, StateVersion)
	}
	for s.st.Version < StateVersion {
		switch s.st.Version {
		case 17:
			if s.st.SearchInstance != "" || s.st.SearchSequence != nil || s.st.SearchJournalEnabled {
				return errors.New("旧主状态已有搜索日志元数据，请恢复配套状态")
			}
			// The validated in-memory candidate is published only after the
			// migration intent and journal have been synchronized by openState.
			s.st.Version = StateVersion
		case 16:
			s.st.Version = 17 // Older binaries must not discard search quotas or proxy bindings.
		case 15:
			s.st.Version = 16 // Existing full and absent policies keep their meanings.
		case 14:
			s.st.Version = 15
		case 13:
			s.st.Egress = ProxyCatalog{Revision: 1}
			s.st.Version = 14
		case 12:
			s.st.Version = 13 // Optional reasoning policies default to legacy; no inferred defaults.
		case 11:
			s.st.ExternalSearch = SearchCatalog{Revision: 1}
			for i := range s.st.Groups {
				s.st.Groups[i].SearchServiceIDs = nil
			}
			s.st.Version = 12
		case 10:
			next, report := convertModelState(s.st)
			if !report.Ready {
				return fmt.Errorf("统一模型迁移冲突，请运行 -check-state-migration（%d 项）", len(report.Conflicts))
			}
			s.st = next
		case 9:
			s.st.Version = 10 // Optional consumer entitlements; legacy users remain unchanged.
		case 8:
			s.st.Version = 9 // Existing users retain unlimited concurrency.
		case 7:
			s.st.Version = 8 // Existing keys remain administrator-owned.
		case 6:
			s.st.Version = 7
		case 5:
			s.st.Version = 6
		case 4:
			// Older binaries must not discard the journal checkpoint.
			s.st.Version = 5
		case 3:
			s.st.Version = 4
		case 0:
			s.st.Version = 1
		case 2:
			s.st.Version = 3
		case 1:
			// Password hashes and budgets must not be silently discarded by an
			// older binary. Plaintext passwords are hashed by Open's Save below.
			s.st.Version = 2
		default:
			return fmt.Errorf("状态文件版本 %d 无法迁移", s.st.Version)
		}
	}
	if err := s.st.ExternalSearch.validate(s.st.Groups); err != nil {
		return err
	}
	if err := s.st.hydrateProxies(); err != nil {
		return err
	}
	return validateUnifiedState(s.st)
}

// applyDefaults 补齐缺失 / 非法字段。
func (s *Store) applyDefaults() {
	def := DefaultSettings()
	st := &s.st.Settings
	if st.CommonPrompt.Validate() != nil {
		st.CommonPrompt = def.CommonPrompt
	}
	if st.CodeArts.ValidateFor("codearts") != nil {
		st.CodeArts = def.CodeArts
	}
	if st.Trae.ValidateFor("trae") != nil {
		st.Trae = def.Trae
	}
	if st.Kiro.ValidateFor("kiro") != nil {
		st.Kiro = def.Kiro
	}
	if st.Claude.ValidateFor("claude") != nil {
		st.Claude = def.Claude
	}
	if st.ChatGPT.ValidateFor("chatgpt") != nil {
		st.ChatGPT = def.ChatGPT
	}
	if st.MobileClaw.ValidateFor("mobileclaw") != nil {
		st.MobileClaw = def.MobileClaw
	}
	if st.TeleAgent.ValidateFor("teleagent") != nil {
		st.TeleAgent = def.TeleAgent
	}
	if st.Qoder.ValidateFor("qoder") != nil {
		st.Qoder = def.Qoder
	}
	if st.WorkBuddy.ValidateFor("workbuddy") != nil {
		st.WorkBuddy = def.WorkBuddy
	}
	if st.Pool.Validate() != nil {
		st.Pool = DefaultPoolSettings()
	}
	if st.ModelAliases == nil {
		st.ModelAliases = def.ModelAliases
	}
	if st.DefaultModel == "" {
		st.DefaultModel = def.DefaultModel
	}
	// 免费权益通道下线后的老状态文件里存的还是 glm-5.3-flash 这类已不存在的模型名，
	// 启动时直接迁移到当前的默认模型。
	if legacyDefaultModels[st.DefaultModel] {
		st.DefaultModel = def.DefaultModel
	}
	// 强制模型优先级最高：它若还是死模型名，每个请求都会 404。
	if legacyDefaultModels[st.ForceModel] {
		st.ForceModel = ""
	}
	if st.RequestTimeout <= 0 {
		st.RequestTimeout = def.RequestTimeout
	}
	if st.MaxRetries <= 0 {
		st.MaxRetries = def.MaxRetries
	}
	if st.LogKeep <= 0 {
		st.LogKeep = def.LogKeep
	}
	// 限流参数留零值时用默认值：老状态文件没有这几个字段，
	// 从 DefaultSettings() 起手 unmarshal 能保住 bool，但 int 需要在这里兜底。
	if st.RateLimitQPS <= 0 {
		st.RateLimitQPS = def.RateLimitQPS
	}
	if st.RateLimitBurst <= 0 {
		st.RateLimitBurst = def.RateLimitBurst
	}
	if st.RateLimitConcurrency < 0 {
		st.RateLimitConcurrency = def.RateLimitConcurrency
	}
	if st.LiveTTLSeconds <= 0 {
		st.LiveTTLSeconds = def.LiveTTLSeconds
	}
	if st.ClaimAfterHour < 0 || st.ClaimAfterHour > 23 {
		st.ClaimAfterHour = def.ClaimAfterHour
	}
	if st.ClaimAfterMinute < 0 || st.ClaimAfterMinute > 59 {
		st.ClaimAfterMinute = def.ClaimAfterMinute
	}
	// 回调端口要么不固定（0），要么落在门户要求的区间内
	if st.LoginPort != 0 && (st.LoginPort < 10000 || st.LoginPort > 65535) {
		st.LoginPort = 0
	}
	if st.PluginName == "" {
		st.PluginName = def.PluginName
	}
	if st.PluginVersion == "" {
		st.PluginVersion = def.PluginVersion
	}
	if st.IDEName == "" {
		st.IDEName = def.IDEName
	}
	if st.IDEVersion == "" {
		st.IDEVersion = def.IDEVersion
	}
	if st.Language == "" {
		st.Language = def.Language
	}
	if st.CORSOrigin == "*" {
		// 历史状态文件里的通配符不再生效，收紧为本机来源。
		st.CORSOrigin = ""
	}
	if s.st.Stats.StartedAt == 0 {
		s.st.Stats.StartedAt = time.Now().Unix()
	}
}
