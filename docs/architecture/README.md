# 项目结构设计 v1

[项目改进待办与分批计划](IMPROVEMENT-BACKLOG-PLAN.md)记录各项优先级、实施约束和验收进度。

[P16 通用渠道管理计划](CHANNEL-MANAGEMENT-PLAN.md)已在本地验证渠道接入、分组授权、多密钥调度和三个客户端入口。参见[管理员操作说明](../MANAGEMENT.md#自定义渠道)。

[P15 自定义上游渠道设计](CUSTOM-CHANNELS-DESIGN.md)（A0–A4 本地验收通过，管理员可配置公网 HTTPS 的 OpenAI 兼容渠道，按分组授权固定来源）。

P13：[积分额度快照持久化设计](CREDIT-SNAPSHOT-PERSISTENCE-DESIGN.md)（C1–C3 本地完成，重启后管理员账号页先显示上次保存的余额，再逐个复核）。

P8 第二阶段：[搜索额度日志 A3 验收](SEARCH-ATTEMPT-PERSISTENCE-DESIGN.md#a3-实施记录)（schema 18 与 P13 已联合验证，生产迁移待确认）。

## 计划状态（2026-12-09）

逐份代码与验收依据、缺失证据见 [P12 核对表](IMPROVEMENT-BACKLOG-PLAN.md#p12-计划文档状态盘点)。下列“已验收”“已部署”均为记录的历史范围；没有独立验收文件的计划只链接其文内结果，不据此扩大真实或部署结论。

| 计划 | 核实状态 | 验收入口 |
|---|---|---|
| [ACCOUNT-EGRESS-PROXY-PLAN](ACCOUNT-EGRESS-PROXY-PLAN.md) | 已实现；首版隔离验收完成；独立页面完整验收、真实出口及部署待核实 | [验收记录](../acceptance/ACCOUNT-EGRESS-PROXY-2026-11-30.md) |
| [ACCOUNT-MODEL-PUBLICATION](ACCOUNT-MODEL-PUBLICATION.md) | 实现及测试在主线；全平台验收执行、真实同步与部署待核实 | [文内说明](ACCOUNT-MODEL-PUBLICATION.md)；独立记录缺口见 P12 |
| [ACCOUNT-MODEL-SYNC](ACCOUNT-MODEL-SYNC.md) | 已扩展为多平台同步；隔离验收有文内记录；真实同步及部署待核实 | [文内说明](ACCOUNT-MODEL-SYNC.md)；独立记录缺口见 P12 |
| [ACCOUNT-ONBOARDING-REDESIGN](ACCOUNT-ONBOARDING-REDESIGN.md) | 已实现并完成隔离验收；真实授权及后续部署待核实 | [验收记录](../acceptance/ACCOUNT-ONBOARDING-2026-11-18.md) |
| [API-KEY-GROUP-ENFORCEMENT-PLAN](API-KEY-GROUP-ENFORCEMENT-PLAN.md) | 已实现，文内隔离验收通过；部署待核实 | [文内说明](API-KEY-GROUP-ENFORCEMENT-PLAN.md)；独立记录缺口见 P12 |
| [CLIENT-COMPACTION-PLAN](CLIENT-COMPACTION-PLAN.md) | 已实现，文内记录隔离回放；部署与 Body Timeout 原因待核实 | [文内说明](CLIENT-COMPACTION-PLAN.md)；独立记录缺口见 P12 |
| [CLIENT-TOOLS-ROUTING-PLAN](CLIENT-TOOLS-ROUTING-PLAN.md) | 已实现；Kiro 指定型号真实验收与历史部署有记录；新型号全平台验证待核实 | [验收记录](../acceptance/KIRO-OPUS-TOOLS-VISION-2026-12-04.md) |
| [CODEX-SEARCH-PLAN](CODEX-SEARCH-PLAN.md) | 已实现、隔离及限定真实闭环完成，历史部署有记录；ChatGPT 原生 alpha 真实权限待核实 | [验收记录](../acceptance/CODEX-BUILTIN-SEARCH-2026-11-28.md) |
| [CONSOLE-FIRST-CALL-PLAN](CONSOLE-FIRST-CALL-PLAN.md) | 三批实现存在，部分隔离验收有记录；整体三批验收与部署待核实 | [文内说明](CONSOLE-FIRST-CALL-PLAN.md)；独立记录缺口见 P12 |
| [DEPLOYMENT-DELIVERY](DEPLOYMENT-DELIVERY.md) | 已完成，保留原验收范围；ARM 真机与公网证书未验收 | [验收记录](../acceptance/DEPLOYMENT-DELIVERY-2026-11-02.md) |
| [DEPLOYMENT-PLAN](DEPLOYMENT-PLAN.md) | D1–D4 完成；后续 v0.3.3 已发布并本机迁移；公网 ACME、ARM 真机仍未验收 | [验收记录](../acceptance/DEPLOYMENT-DELIVERY-2026-11-02.md) |
| [EXTERNAL-SEARCH-POOL-PLAN](EXTERNAL-SEARCH-POOL-PLAN.md) | 已实现，文内记录隔离验收；真实服务商与部署待核实 | [文内说明](EXTERNAL-SEARCH-POOL-PLAN.md)；独立记录缺口见 P12 |
| [EXTERNAL-WEB-SEARCH-PLAN](EXTERNAL-WEB-SEARCH-PLAN.md) | 第一版已实现，文内真实 Pi 记录；生产部署待核实 | [文内说明](EXTERNAL-WEB-SEARCH-PLAN.md)；独立记录缺口见 P12 |
| [GROUP-LIFECYCLE-ALIGNMENT-PLAN](GROUP-LIFECYCLE-ALIGNMENT-PLAN.md) | 已实现，文内隔离验收完整；部署待独立核实；旧全局密钥规则已被强制分组计划取代 | [文内说明](GROUP-LIFECYCLE-ALIGNMENT-PLAN.md)；独立记录缺口见 P12 |
| [GROUP-MODEL-DIRECTORY-PLAN](GROUP-MODEL-DIRECTORY-PLAN.md) | 实现和测试已入主线；测试执行、浏览器与部署待核实 | [文内说明](GROUP-MODEL-DIRECTORY-PLAN.md)；独立记录缺口见 P12 |
| [INTERNAL-UPSTREAM-LAYOUT](INTERNAL-UPSTREAM-LAYOUT.md) | 设计已审查、尚未实施首批迁移 | [文内说明](INTERNAL-UPSTREAM-LAYOUT.md)；独立记录缺口见 P12 |
| [MIGRATION](MIGRATION.md) | M1–M7 在所选单实例范围已完成，多实例不在已完成范围 | [验收记录](../acceptance/STRUCTURE-M7-COMPLETE-2026-11-02.md) |
| [MODEL-CAPABILITY-REPAIR-PLAN](MODEL-CAPABILITY-REPAIR-PLAN.md) | 实现和隔离验收完成；真实验收部分完成、专项部署待核实 | [验收记录](../acceptance/SOURCE-CAPABILITIES-R2-2026-11-07.md) |
| [MODEL-CATALOG-SYNC-PLAN](MODEL-CATALOG-SYNC-PLAN.md) | P1–P4 已实现，文内隔离验收通过；部署待独立核实 | [文内说明](MODEL-CATALOG-SYNC-PLAN.md)；独立记录缺口见 P12 |
| [MODEL-PRICING-FALLBACK-PLAN](MODEL-PRICING-FALLBACK-PLAN.md) | 已实现，隔离结果在正文；真实结算及部署待核实 | [文内说明](MODEL-PRICING-FALLBACK-PLAN.md)；独立记录缺口见 P12 |
| [RATE-LIMIT-SETTLEMENT-PLAN](RATE-LIMIT-SETTLEMENT-PLAN.md) | 规则及测试已入主线；部署待独立核实 | [文内说明](RATE-LIMIT-SETTLEMENT-PLAN.md)；独立记录缺口见 P12 |
| [REASONING-CONTROL-PLAN](REASONING-CONTROL-PLAN.md) | 首批与 52 来源扩展已实现并有真实/部署记录；全平台扩展未完成 | [验收记录](../acceptance/REASONING-CONTROL-DEPLOY-2026-11-27.md) |
| [RESPONSES-FAILURE-PLAN](RESPONSES-FAILURE-PLAN.md) | 已实现，文内隔离结果；真实与部署待核实 | [文内说明](RESPONSES-FAILURE-PLAN.md)；独立记录缺口见 P12 |
| [SUB2API-CONCURRENCY-USAGE-PLAN](SUB2API-CONCURRENCY-USAGE-PLAN.md) | 预算/并发分离与部分用量已实现；完整执行验收与部署待核实；有界读取已撤回 | [文内说明](SUB2API-CONCURRENCY-USAGE-PLAN.md)；独立记录缺口见 P12 |
| [SUB2API-MODEL-METADATA-PLAN](SUB2API-MODEL-METADATA-PLAN.md) | 源码与隔离部分完成；迁移、部署和 Pi 生效待核实 | [验收记录](../acceptance/TELEAGENT-LIMITS-2026-11-23.md) |
| [SUB2API-PLATFORM-EXPANSION-PLAN](SUB2API-PLATFORM-EXPANSION-PLAN.md) | 工程及隔离交付完成，整体部分完成；真实账号各模式、跨系统及发布部署待核实 | [验收记录](../acceptance/SUB2API-PLATFORM-P6-2026-11-16.md) |
| [SUB2API-PROTOCOL-ALIGNMENT-PLAN](SUB2API-PROTOCOL-ALIGNMENT-PLAN.md) | 已实现、隔离验收和历史本机部署通过；源码已在主线，真实推理未验收 | [验收记录](../acceptance/SUB2API-PROTOCOL-ALIGNMENT-2026-11-17.md) |
| [SYSTEM-SERVICE-INSTALL](SYSTEM-SERVICE-INSTALL.md) | 已实现、隔离系统服务验收及 v0.3.5 发布完成；不代表当时本机已改系统服务 | [验收记录](../acceptance/SYSTEM-SERVICE-INSTALL-2026-11-03.md) |
| [TARGETED-REFACTOR-PLAN](TARGETED-REFACTOR-PLAN.md) | 三步已实现及隔离验收完成；未据此宣称生产验收 | [验收记录](../acceptance/TARGETED-REFACTOR-2026-12-02.md) |
| [TELEAGENT-LOGIN-DESIGN](TELEAGENT-LOGIN-DESIGN.md) | 自动交接及隔离验收完成；真实认证、远程 HTTPS、桌面跨平台与部署待核实 | [验收记录](../acceptance/TELEAGENT-CONNECTOR-2026-11-05.md) |
| [UNIFIED-MODELS-MIGRATION](UNIFIED-MODELS-MIGRATION.md) | 配套迁移矩阵已实现并隔离验收；生产 10→11 执行待核实 | [验收记录](../acceptance/UNIFIED-MODELS-U2-2026-11-05.md) |
| [UNIFIED-MODELS-PLAN](UNIFIED-MODELS-PLAN.md) | U1–U6 完成、限定真实通过；后续已有线上共享名称记录；最初生产迁移及正式发布待核实 | [验收记录](../acceptance/UNIFIED-MODELS-U6-2026-11-05.md) |
| [WORKBUDDY-RETRY-AND-HEALTH-PLAN](WORKBUDDY-RETRY-AND-HEALTH-PLAN.md) | 1–3 已完成，6 部分完成，4–5 未启动；历史部署已核实 | [验收记录](../acceptance/LIVE-WORKBUDDY-2026-12-06.md#部署) |

## 原结构设计与迁移记录

日期：2026-11-02。状态：**M1–M7 已完成，M7 范围为单实例多用户**。

全局统一模型 U1–U6 已完成。11/05 的未部署记录保留原时点；[11/27 思考控制部署验收](../acceptance/REASONING-CONTROL-DEPLOY-2026-11-27.md) 已记录共享名称线上调用。原始生产迁移与正式发布记录缺口见 P12。

本文描述目标结构及实施进度。Go 工程已整体迁入 `backend/`，入口为 `backend/cmd/panel`，现有业务包和嵌入页面位于 `backend/internal/`。独立前端和准入/存储边界已完成；M6 已增加公共提示词继承和分组产品规则；M7 已增加单实例普通用户、分组授权和共享预算，多实例运行需要另行设计。当前功能说明继续以仓库 README 和使用文档为准。

已建立 `AGENTS.md` 和 `deploy/` 补充示例；独立 `frontend/` 与 `backend/internal/webui` 已接通，见 [M4 验收](../acceptance/STRUCTURE-M4-COMPLETE-2026-11-02.md)。迁移前基线为 `74a2a9a`，标签 `baseline/pre-structure-20261101`，见 [基线记录](../acceptance/STRUCTURE-BASELINE-2026-11-01.md)。

M3 当前完成状态见 [完整验收](../acceptance/STRUCTURE-M3-COMPLETE-2026-11-02.md)：搜索与型号解析已有唯一业务归属，HTTP 保留协议和原子入口适配；生产业务依赖检查覆盖间接路径。以下各批说明按当时进度记录，其“待迁移”不是当前待办。后续任务以 [迁移阶段](MIGRATION.md#阶段和完成条件) 为准。

工程布局、产物与本机更新结果见 [M2 验收](../acceptance/STRUCTURE-M2-2026-11-01.md)。中立账号与依赖装配见 [M3 第一批验收](../acceptance/STRUCTURE-M3-1-2026-11-01.md)。

CodeArts 对话适配包装、普通单次执行与协议聚合见 [M3 第二批验收](../acceptance/STRUCTURE-M3-2-2026-11-01.md)。这两批尚未完成整个 HTTP/业务分离。

WorkBuddy/Trae 单次执行与聚合分离见 [M3 第三批验收](../acceptance/STRUCTURE-M3-3-2026-11-01.md)。三平台已共享单次执行边界，全局请求编排和管理业务仍待分离。

提示词恢复和摘要准备分离见 [M3 第四批验收](../acceptance/STRUCTURE-M3-4-2026-11-01.md)。恢复编排归 gateway，纯摘要准备归 requestpolicy；全局换号、摘要执行、凭据和管理业务继续分批迁移。

摘要执行与完整性分离见 [M3 第五批验收](../acceptance/STRUCTURE-M3-5-2026-11-01.md)。gateway 持有私有缓冲及有限截断重试；备用型号权限、计量和冷却通过 server hook 保留原入口。

全局换号和短恢复分离见 [M3 第六批验收](../acceptance/STRUCTURE-M3-6-2026-11-01.md)。gateway 持有重试/取消/租约循环，server 保留原子准入、权限预算和平台错误策略；凭据与管理业务仍待分离。

WorkBuddy/Trae 凭据协调分离见 [M3 第七批验收](../acceptance/STRUCTURE-M3-7-2026-11-01.md)。accounts 持有按账号的解析/刷新互斥，平台执行原生刷新，Store 保留条件提交；CodeArts 沿用现有 Manager。

WorkBuddy/Trae 分阶段登录与导入分离见 [M3 第八批验收](../acceptance/STRUCTURE-M3-8-2026-11-01.md)。accounts 管授权会话、预览确认和保存协调；HTTP 保留原接口与脱敏，平台保留协议，CodeArts 登录沿用原实现。

CodeArts 登录协调分离见 [M3 第九批验收](../acceptance/STRUCTURE-M3-9-2026-11-01.md)。accounts 管预览与保存协调，平台适配器保留原生登录状态机和 STS 核验；普通凭据刷新与其余管理业务仍待分离。

CodeArts 凭据运行时分离见 [M3 第十批验收](../acceptance/STRUCTURE-M3-10-2026-11-01.md)。accounts 持有原账号锁、缓存、最新快照与提交协调；Manager 单向委托，保留平台原生 IDE/DPoP 和错误策略。账号管理其余业务、备用型号授权和进程生命周期仍待分离。

账号基础管理协调分离见 [M3 第十一批验收](../acceptance/STRUCTURE-M3-11-2026-11-01.md)。账号服务负责既有管理操作的保存与缓存失效顺序，平台适配器负责 CodeArts 构造与导出；HTTP 保留原字段和错误映射。备用型号授权、其余管理业务和应用/后台生命周期仍待分离。

摘要备用型号准备协调分离见 [M3 第十二批验收](../acceptance/STRUCTURE-M3-12-2026-11-01.md)。gateway 负责目录、平台/地区、冷却及授权复核顺序，requestpolicy 负责替换请求准备；HTTP 仅投影当前数据并调用既有权限/预算入口。其余管理业务和应用/后台生命周期仍待分离。

分组与 API 密钥管理分离见 [M3 第十三批验收](../acceptance/STRUCTURE-M3-13-2026-11-01.md)。`access.Management` 负责模型来源归一化、密钥引用、分组绑定和预算配置协调；Store 继续负责原子保存与权限发布。全局设置、模型策略、目录/测活、奖励/成长任务及后台生命周期仍待迁移。

全局设置与模型策略协调分离见 [M3 第十四批验收](../acceptance/STRUCTURE-M3-14-2026-11-01.md)。config 负责配置值、纯校验和管理保存协调；Store 继续发布设置并持有原持久化事务，HTTP 应用既有身份头和限流。目录/测活缓存、价格/认证会话归属、积分/成长任务和后台生命周期仍待收尾。

目录刷新、缓存及模型测活分离见 [M3 第十五批验收](../acceptance/STRUCTURE-M3-15-2026-11-01.md)。catalog 持有原刷新状态和三把独立的锁，借用既有 Registry 与平台操作；目录解析、分组映射、普通推理和账号探活保持原入口。价格/认证会话、积分/成长任务及后台生命周期仍待迁移。

第十六批完成积分查询/缓存和每日领奖编排分离，详情见 [M3 第十六批验收](../acceptance/STRUCTURE-M3-16-2026-11-01.md)。成长任务执行与应用后台生命周期仍待迁移。

第十七批完成成长任务编排与未知对话检查点分离，详情见 [M3 第十七批验收](../acceptance/STRUCTURE-M3-17-2026-11-01.md)。付费任务保留原准入与计量入口，CodeArts/Trae 不能进入 WorkBuddy 成长能力；活动列表/邀请、价格/管理员会话、应用后台生命周期和整体验收仍待实施。

第十八批完成活动列表/邀请边界分离，详情见 [M3 第十八批验收](../acceptance/STRUCTURE-M3-18-2026-11-01.md)。账号选择归 jobs.Welfare，原生协议与结果投影归 upstream/codearts，外部每日状态沿用 Rewards；价格/管理员会话、应用后台生命周期与整体验收仍待处理。

第十九批完成价格管理与管理员会话注册表分离，详情见 [M3 第十九批验收](../acceptance/STRUCTURE-M3-19-2026-11-01.md)。usage 只持价格值/校验和管理协调，access 持原会话注册表；严格价格事务、历史结算和密码保存继续沿用 Store。应用后台生命周期、边界收尾和整体验收仍待处理。

第二十批完成应用与后台生命周期分离，详情见 [M3 第二十批验收](../acceptance/STRUCTURE-M3-20-2026-11-01.md)。app 持 HTTP 启动/排空及最终保存顺序，jobs 持原领奖定时循环；main 保留参数、初始化、导入/导出、信号与致命退出。没有新增后台等待、重试或请求路径调用。M3 边界收尾与整体验收仍待完成。

M5 当前实现与完整验收见 [M5 报告](../acceptance/STRUCTURE-M5-COMPLETE-2026-11-02.md) 和 [ADR 0009](../adr/0009-runtime-storage-ownership.md)：运行状态仍由 storage 单独持有，不增加权限缓存或第二套锁。

## 设计决策

采用一个仓库、一个 Go 模块、独立前端工程、单进程部署的模块化单体。按业务能力划分代码，通过本地函数和少量接口协作。首先支持更多平台、模型和管理功能；多用户权限和多实例运行作为明确的后续扩展，不在目录迁移中顺带实现。

开发时前端与后端分别运行；发布时把前端静态产物嵌入 Go 二进制。管理 API 和推理 API 共用进程，拥有独立的鉴权入口。账号、配置、凭据和用量保存在外部运行目录。

这次设计的交付物：

| 文档 | 解决的问题 |
| --- | --- |
| [模块与依赖](MODULES.md) | 数据归属、包依赖、平台扩展、旧代码迁移位置 |
| [请求与状态](RUNTIME.md) | 模型映射、提示词、并发原子性、刷新、重试、用量与恢复 |
| [工程与部署](ENGINEERING.md) | 前端、API 契约、构建、部署、CI、AGENTS 与 skills |
| [迁移与验收](MIGRATION.md) | 分阶段实施、进入条件、行为验证、性能门槛、回退 |
| [ADR 0007](../adr/0007-modular-monolith.md) | 本次取舍及与历史 ADR 的关系 |

## 当前结构的依据

以下来自本次工作区静态检查，并非正在运行的服务或生产部署状态：

- [Server](../../backend/internal/server/server.go) 同时持有 HTTP、CodeArts 客户端、通用平台注册表、登录和任务运行状态。
- [Store](../../backend/internal/storage/store.go) 是持久化、租约和预算事务的唯一所有者，纯选择委托 scheduler；[选号入口](../../backend/internal/storage/pool.go) 已在同一临界区复核权限、选择实际型号和占用账号并发。
- 通用账号已迁入 [accounts](../../backend/internal/accounts/account.go)，账号类型本身仅依赖标准库；凭据协调只依赖中立 provider 契约。旧 `session` 字段通过不透明只读值保留，由 [兼容编码器](../../backend/internal/storage/account_codec.go) 在加载状态时还原 CodeArts 会话，保持 schema 6 和代际指针。
- [app.Build](../../backend/internal/app/app.go) 创建平台客户端、注册 WorkBuddy/Trae 并连接刷新提交回调；Server 接收明确依赖，不再负责创建和注册平台客户端。[app.Start/Runtime.Close](../../backend/internal/app/runtime.go) 持原 HTTP/后台运行生命周期，main 仍处理信号与初始化。
- [gateway.Completions](../../backend/internal/gateway/completions.go) 执行已授权、已选号的单次 CodeArts 对话，借助 [CodeArts 适配包装](../../backend/internal/upstream/codearts/adapter.go) 调用既有签名客户端；普通流式即时回调，非流式保留原空响应回退。摘要由 gateway 执行，备用型号权限和平台错误策略仍在 server，准入协调归 gateway.Admission，事务归 storage。
- WorkBuddy/Trae 经 [upstream.BindStream](../../backend/internal/upstream/stream.go) 绑定已解析凭据及请求标识，同样调用 `gateway.Completions`；各自原生适配器不变。非流式仍由流式聚合，维持 32MiB 上限；凭据刷新经 [accounts.ProviderCredentials](../../backend/internal/accounts/provider_credentials.go) 协调，沿用原生适配器和 Store 条件提交；提示词恢复由 gateway 执行，server 提供原计量及权限/预算 hook。
- [gateway.RunPromptPolicy](../../backend/internal/gateway/prompt_policy.go) 负责有限的提示词恢复；[摘要准备](../../backend/internal/requestpolicy/summary.go) 保留原识别规则和请求参数。[gateway.RunSummary](../../backend/internal/gateway/summary.go) 持有完整性缓冲和有限截断重试；[gateway.RunAccountRetry](../../backend/internal/gateway/retry.go) 负责全局换号及租约生命周期，[RunRecovery](../../backend/internal/gateway/recovery.go) 负责同租约有限恢复；平台判定、权限预算、原子准入和账本保留原入口。
- [平台接口](../../backend/internal/provider/provider.go) 已存在；搜索、奖励、成长任务采用可选能力接口，可以继续利用。
- [协议转换](../../backend/internal/protocol/anthropic.go)、[Responses 兼容](../../backend/internal/responsescompat/chatcompletions_responses_bridge.go)、[提示词处理](../../backend/internal/requestpolicy/request_policy.go) 已有可复用边界。
- [frontend](../../frontend/README.md) 按页面组织 SFC 和功能控制器；[webui](../../backend/internal/webui/assets.go) 嵌入构建产物，[web.go](../../backend/internal/server/web.go) 同源输出并保留 CSP。
- Go 当前只使用标准库，没有 `go.sum`；已有 ADR、CI、跨平台检查、用量账本与验收脚本，不重新建立一套平行体系。

## 目标目录

以下是目标位置。模块在对应迁移阶段出现；不提前创建空包、占位服务或无法运行的模板。

```text
codearts2api-panel/
├── backend/
│   ├── cmd/
│   │   ├── panel/                 服务入口与命令行参数
│   │   └── probe/                 运维探测命令
│   ├── internal/
│   │   ├── app/                   构造依赖、启动和关闭
│   │   ├── domain/                少量共享标识、引用、错误分类
│   │   ├── httpapi/
│   │   │   ├── admin/             管理 HTTP 接口
│   │   │   └── inference/         Chat、Responses、Messages、搜索入口
│   │   ├── gateway/               请求生命周期与准入协调器
│   │   ├── protocol/              客户端协议转换和编码
│   │   ├── accounts/              账号元信息、登录及刷新协调
│   │   ├── access/                管理会话、密钥、分组与授权
│   │   ├── config/                配置值、校验和管理保存协调
│   │   ├── catalog/               原始模型目录、映射解析和预设
│   │   ├── scheduler/             候选排序与选择算法
│   │   ├── policy/                提示词与清洗策略
│   │   ├── usage/                 计量、价格、预算规则、结算
│   │   ├── upstream/              平台接口、注册表、能力和错误契约
│   │   │   ├── codearts/
│   │   │   ├── workbuddy/
│   │   │   └── trae/
│   │   ├── storage/               文件读写、迁移、事务与账本实现
│   │   ├── jobs/                  后台账号维护和成长任务编排
│   │   └── webui/                 静态页面托管及生成的 dist/
│   └── go.mod                     模块名继续为 codearts2api
├── frontend/
│   ├── src/
│   │   ├── app/                   入口、路由、全局会话
│   │   ├── features/              accounts、groups、models、usage 等
│   │   ├── api/                   HTTP 客户端与生成的数据类型
│   │   ├── components/            跨功能通用组件
│   │   ├── layouts/
│   │   └── styles/                主题变量与基础样式
│   ├── package.json
│   └── pnpm-lock.yaml
├── api/                           管理 API 契约；推理兼容性说明
├── deploy/                        systemd、反代和特定环境示例
├── configs/                       可运行的最小示例，不保存真实状态
├── scripts/                       构建、检查、发布、迁移命令
├── tests/                         跨进程验收与脱敏协议样本
├── docs/
│   ├── architecture/              本设计及后续更新
│   ├── adr/                       沿用现有设计决策目录
│   └── acceptance/                实际验收记录
├── skills/                        有成熟流程后按需加入
├── .github/workflows/
├── AGENTS.md                      实施时建立的开发约定
├── Dockerfile                     标准镜像构建入口
├── docker-compose.yml             唯一基础 Compose 配置
├── Makefile                       统一开发命令
├── build.sh / start.sh            保留兼容的用户启动入口
├── README.md / CONTRIBUTING.md / SECURITY.md
└── LICENSE / 平台来源许可文件
```

`backend/go.sum` 仅在实际引入第三方 Go 依赖时生成。`data/`、`bin/`、`artifacts/` 等本机运行产物继续排除于版本管理。Compose 和 Dockerfile 保留根入口，`deploy/` 放环境补充，不复制另一份基础配置。发布说明沿用提交记录与 Release，不额外引入需要人工同步的第二套变更记录。

## 模块协作

```mermaid
flowchart LR
    Client[模型客户端] --> HTTP[推理 HTTP]
    UI[管理前端] --> Admin[管理 HTTP]
    HTTP --> Gateway[Gateway 请求执行]
    Gateway --> Admission[准入协调器]
    Admission --> Rules[权限、模型解析、调度、预算规则]
    Gateway --> Adapter[平台适配器]
    Adapter --> Remote[上游]
    Admin --> Services[账号、分组、模型、策略等业务]
    Services --> Storage[存储]
    Services --> Config[已提交配置发布]
    Config --> Admission
    Gateway --> Usage[请求结束结算]
    Usage --> Storage
```

图中的框是同一进程内的职责，不是多个网络服务。准入协调器属于 `gateway`；`scheduler` 只做选择算法。它们共享一次原子准入操作，不能拆成各自独立加锁后拼接的检查。

全局统一模型 U1–U6 已完成；[U4 验收](../acceptance/UNIFIED-MODELS-U4-2026-11-05.md) 覆盖列表、推荐参数及严格版本化 HTTP 接口，[U5 验收](../acceptance/UNIFIED-MODELS-U5-2026-11-05.md) 覆盖模型页、分组授权和版本化编辑器。[U6 验收](../acceptance/UNIFIED-MODELS-U6-2026-11-05.md) 覆盖 Pi、完整回归、本地包及隔离升级恢复；当时的未部署状态已由后续线上记录补充（见上方计划索引）；[后续真实验证](../acceptance/UNIFIED-MODELS-LIVE-2026-11-05.md) 已覆盖 WorkBuddy/Trae 的 deepseek-v4.1-flash 文本与工具，其他平台/型号未验证。

## 扩展的边界

- 新增已有协议的平台：实现 `upstream` 契约、注册能力、补专属登录表单和契约测试。若引入新的协议能力，再明确扩展协议边界，不能承诺任何平台永远只修改一个文件。
- 新增管理功能：在对应 feature 和后端业务模块中增加行为，不把状态塞入全局 `Server` 或前端全局 store。
- 增加账号和模型：使用动态目录与配置快照，不把历史“81 个模型”固化成总量限制。
- 增加真实用户：独立设计用户归属、授权与管理员权限；现有 Group 是账号/模型访问范围，不等同于租户。
- 增加进程或服务器：先建立共享租约、预算原子操作、凭据刷新所有权和任务领取机制，再允许多个实例运行。

## 不变量

公开型号与实际型号分别记录；权限不能被别名或隐藏入口绕过；并发租约释放幂等；已消费上游响应后保持现有禁止重放的边界；多次尝试使用同一总超时和预算；协议转换保留工具、拒绝、推理、未知字段与数字精度；账本失败不把实际消耗伪装为零；凭据轮转不能用旧备份覆盖。

具体定义见 [请求与状态](RUNTIME.md)。所有重构阶段须验证这些行为，不能以“只是搬文件”为由跳过。

账号探活和推荐参数生成见 [M3 第二十一批验收](../acceptance/STRUCTURE-M3-21-2026-11-01.md)。搜索执行、统一请求型号解析和全阶段收尾见 [M3 完成验收](../acceptance/STRUCTURE-M3-COMPLETE-2026-11-02.md)，具体归属见 [完成项](MIGRATION.md#m3-完成项)。

R4 实施记录：[新增来源与全部 23 平台状态](../acceptance/REASONING-CONTROL-R4-2026-11-27.md)。
