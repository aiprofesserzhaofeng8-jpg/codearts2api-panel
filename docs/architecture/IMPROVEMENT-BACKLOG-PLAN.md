# 项目改进待办与分批计划

状态（2026-12-13）：**生产已升级至 v0.5.13 本地版，schema 18**。各项最新进度、证据和未决事项以[发布验收清单](../releases/V0.5.13-LOCAL.md#计划核对)为准。初查和 P12 的历史核对表保留原时间口径。

日期：2026-12-08（同日按代码复核修订）。基线：`origin/main` `b24a985`，状态 schema 17。扫描时生产实例运行 `v0.5.6-local.20261206194657`。

初次盘点采用只读扫描。扫描范围：各包代码量、storage 写盘路径、日志与 `/metrics`、CI 与 Sub2API 兼容检查、开放 issue、本地及远端分支、`docs/architecture/` 中各计划的状态。当时没有运行性能测试或覆盖率统计，没有读取生产状态文件，也没有调用真实上游。

## 总体约束

- 每批单独建分支、单独验收，不能在同一批里同时改协议行为、存储语义和页面。
- P8 已按获批设计从 schema 17 升到 18。后续保持 schema 18；确有必要升级时，另写设计，确认后再动手。
- 不新增依赖。Go 标准库 `log/slog` 不算新依赖；CI 工具只装在 CI 环境里，不写进 go.mod。
- 遵守 AGENTS.md：
  - storage 是锁、凭据 CAS、账本和文件提交的唯一所有者。
  - 准入、选号、占位必须在同一个原子入口内完成。
  - 严格保存要回滚；只记日志的保存失败要和它区分开。
- `backend/internal/responsescompat/upstream.json` 锁定了 Sub2API 原样引入的文件，`scripts/check-sub2api-compat.py` 在 CI 中校验哈希。原样文件不能为了 lint 或风格问题修改；`adapted_source_files` 之外的改动需要先评审兼容性。
- 真实推理、领奖、凭据刷新，只在用户明确授权的范围内执行。

## 优先级总览

| 编号 | 事项 | 优先级 | 风险 | 依赖 |
|---|---|---|---|---|
| P1 | 整理主工作树和本地分支 | 高 | 低（只整理，不删除） | 无 |
| P2 | 按顺序合并四条已提交分支，统一打包 | 高 | 中（两组文件重叠） | 建议先做 P1 |
| P3 | 打 `v0.5.6` 标签，清理远端分支 | 中 | 低 | P2 |
| P4 | 核实并关闭 issue #1 | 中 | 低 | 无 |
| P5 | 结构化日志（`log/slog`） | 高 | 低 | 无；建议在 P2 之后做，减少冲突 |
| P6 | `finish_reason: error` 转为错误并计入健康统计 | 中 | 中 | 无 |
| P7 | `/metrics` 指标补充（方案 A 已部署） | 低 | 低 | 无 |
| P8 | 请求路径上的整份状态写盘：测量与优化 | 中 | 测量低，改动中 | 无 |
| P9 | 补 access 安全边界测试 | 中 | 低 | 无 |
| P10 | 补 responsescompat 本地适配的回归测试 | 中 | 低 | 无 |
| P11 | CI 接入 lint 和 govulncheck | 中 | 低 | 无 |
| P12 | 计划文档状态盘点 | 低 | 低 | P2 完成后更准确 |
| P13 | 已确定的功能待办 | 按项 | 按项 | 见各项 |
| P14 | Kiro 等响应头超时：区分日志原因并测量等待 | 中 | 日志低，超时值待测 | 确定数值需一次授权真实 Opus 请求 |
| P15 | [自定义上游渠道](CUSTOM-CHANNELS-DESIGN.md) | A0–A4 本地验收通过 | 高，涉及密钥去向和分组授权 | 真实渠道需另行确定目标、密钥和预算 |
| P16 | [通用渠道管理](CHANNEL-MANAGEMENT-PLAN.md) | 高 | 高，涉及模型发布和分组访问 | P15 |
| P17 | [网关压力与并发验收](../benchmarks/GATEWAY-LOAD-2026-12-19.md) | 高 | 仅隔离负载；不改结算语义 | P16 |
| P18 | [用量账本同步组提交](USAGE-GROUP-COMMIT.md) | 高 | 高，涉及计费与崩溃恢复 | P17 |

后续发布应先核对主线是否包含已部署的源码提交 `58dc360`。远端清理、issue 回复和生产配置分别确认。

## P1 主工作树和本地分支盘点（已完成）

初查 129 个未提交路径中有 4 个有效差异、6 个验收产物、119 个已并入或被主线替代。领先的 9 个提交均无需重放。12 月 12 日的复盘报告在仓库外的持久备份目录；12 月 13 日主工作树已在干净的 main。

## P2 四条分支整合（已完成）

按 Kiro 上下文估算、Kiro 思考档位、积分刷新、搜索与抓取的顺序整合，每步均通过 `make check`。[PR #13](https://github.com/aiprofesserzhaofeng8-jpg/codearts2api-panel/pull/13) 已合并至 main（`ff14e51`）。生产于 2026-12-09 12:08 升级到 `v0.5.6-local.20261209114918`。

## P3 版本标签与分支清理

本地 `v0.5.6` 标签指向 `ff14e51`，已有更新标签至 `v0.5.10`。未核实远端发布说明；分支清理仍需确认。以下为初查快照：

- 最新标签是 `v0.5.5`，生产运行的是 `v0.5.6-local.*`。
- 远端除 `main` 外还有：`archive/main-before-20261122`、`develop`、`feat/officeace-callback-paste`、`feat/stream-idle-timeout`、`refactor/internal-upstream-layout`、`refactor/upstream-officeace-pilot`，以及 `release/live-workbuddy`、`release/v0.5.0-candidate`、`release/v0.5.6-prep`、`release/workbuddy-health`。

做法：

1. P2 完成后，给 `main` 打 `v0.5.6` 标签并写发布说明。`docs/releases/` 目前只有一份草稿，需要先确定格式。
2. 列出所有远端分支及其是否已合并（`git branch -r --merged origin/main`），由用户勾选要删除的分支。`archive/*` 和 `release/*` 默认保留。

推送标签和删除远端分支，都要先经用户确认。

## P4 核实并关闭 issue #1

已完成本地核实，回复草稿待维护者发布。v0.4.21 中被拒绝的不带后缀来源 `codearts/deepseek-v4.1-flash` 已有工具闭环验收及目录声明。当前版本在相同分组和单来源配置下可转发该工具请求。

`TestIssue1QualifiedOnlyCodeArtsCapabilityErrors` 在 HTTP 入口覆盖原请求和三种拒绝条件。客户端工具、图片、超出来源上限的输出分别返回具体原因，三个拒绝均未调用假上游。14 个 CodeArts 来源的声明已逐项核对。[请求结果及目录核查表](../acceptance/ISSUE-1-CODEARTS-2026-12-09.md)

## P5 结构化日志（第一批已合并，搜索日志本地验收通过）

app 装配标准库 slog，默认文本，可选 JSON。失败尝试与重试决定合记一条；模型和账号只在冷却实际开始或延长时记录到期时间。CodeArts 原生 Manager 和共享 ProviderCredentials 两个续期出口都已接入。搜索沿用原有字段。事件名和检索方法见[故障排查](../TROUBLESHOOTING.md#用请求-id-查失败原因)。

范围限于账号重试、WorkBuddy 同租约重试、推理冷却、凭据续期和外部搜索失败。后台探活触发的账号熔断、提示词替换和摘要内部重试、代理与搜索服务冷却未新增独立事件；既有启动等普通日志留待后续。正常请求不逐帧写日志。

`TestSearchCooldownAcrossRequests` 原先从全局 log 截取输出并匹配旧文本格式。现改为注入 JSON Logger，按字段逐项断言，禁止字符串检查同时覆盖注入 Logger 与全局 log（`ce766dc`）。本地 `make check` 及 server、gateway、accounts 的 race 测试均已通过，远端 CI 待验收。

## P6 `finish_reason: error` 的处理

状态（2026-12-13）：**Cline 已通过网关回归；其他平台保留为观察项**。[P4c 验收记录](../acceptance/SUB2API-PLATFORM-P4C-2026-11-16.md)记载了 Cline 的协议依据。[normalizeReasoning](../../backend/internal/cline/stream.go) 已将该结束原因转成 502「Cline 返回了无效或不完整的响应」，无需修改生产逻辑。

[TestClineErrorFinishAtGateway](../../backend/internal/server/cline_finish_test.go) 使用两个可用账号、两次尝试预算，模拟先返回部分正文、再返回错误结束帧和 `[DONE]`。Chat、Responses、Messages 三个入口均验证：

- 流式已输出正文时 HTTP 状态保持 200，分别以 Chat 错误对象、`response.failed`、Messages 的 `error` 事件报告失败。上游仅调用一次，禁止换号重放。
- 非流式尚未交付正文，允许按原策略换号。两个账号均失败时返回 HTTP 502，不交付部分正文。
- 两种模式均只记一条状态为 502 的请求日志。每个失败账号下的对应模型只增加一次失败并冷却，账号整体不受罚，租约释放。

未找到其他平台的明确样例。失败日志不保留原始 SSE，未匹配到结束原因不能证明它从未出现。后续取得可归属平台的脱敏样例后，再复核该平台的解码和健康分类，不改共享协议规则。

## P7 `/metrics` 指标补充

状态：**方案 A 已随 v0.5.13 本地版部署**。采集时从用量历史末尾复制最多 1,000 条记录，在锁外按平台汇总请求失败比例、成功流的首字延迟、账号展示名变化及搜索失败。沿用管理员鉴权，不在转发路径增加计数器，不新增锁域，不修改状态格式。

历史尝试仅保存展示名，无法区分同名账号。精确换号次数及未结算的服务商失败不从重试次数推算。见[指标口径与查询示例](../TROUBLESHOOTING.md#按平台查看近期指标)和[网关回归测试](../../backend/internal/server/recent_metrics_test.go)。

## P8 请求路径上的整份状态写盘

状态：**A1–A3 已完成，2026-12-13 生产已迁移到 schema 18**。备份恢复与双日志重放已在隔离环境验收；生产升级前后搜索额度一致。见[设计文档 A3 实施记录](SEARCH-ATTEMPT-PERSISTENCE-DESIGN.md#a3-实施记录)。

第 1、2 步已完成。[清点表、合成状态基准和复现命令](../benchmarks/STATE-WRITE-2026-12-09.md)记录了锁内完整写盘的调用链、三种规模的耗时、分配及并发选号分位数。限额外部搜索每次实际尝试保存预留，只有符合退回条件的失败尝试再保存一次。普通客户端的目录查询也可异步触发分区保存和默认模型同步。

原计划与范围：

3. 只有数据证明有必要时才修改，按改动由小到大的顺序：
   - 把重复出现的“序列化、写盘、失败回滚”抽成 storage 内部的一个函数，不改变语义。
   - 评估 `MarshalIndent` 改为 `Marshal`：会减小体积，但人工查看状态文件会更难，需要用户确认。
   - 搜索额度的预留和退回已按方案 A 改用独立同步日志。
4. 本批不做：在锁外序列化事务写入、合并写入、拆分状态文件。

验收：拿到基准数据；如果做了修改，严格保存的回滚测试和搜索额度测试全部通过。

## P9 access 安全边界测试

状态：已随 PR #16 合并（`137c7b4`）。下列规模为初查数据：access 包有 1516 行生产代码、342 行测试代码。部分行为由 server 包的测试间接覆盖。

做法：先运行 `go test -coverpkg=./internal/access/... ./...` 统计跨包覆盖率，找出未覆盖的分支，再补测试。优先补：会话过期与 revision 失效、admin 和 user 角色隔离、密码找回时复核已验证邮箱、OAuth state 只能使用一次、首次安装不能签发会话。

## P10 responsescompat 本地适配的回归测试

状态：`d26884e` 增加回归，`13fcaa7`、`2dbcf3f` 修复推理条目与拒绝内容，已随 PR #16 合并。初查：

- responsescompat 有 5493 行生产代码，本地测试 352 行。
- 大部分文件从 Sub2API 原样引入，由 `upstream.json` 锁定。CI 的 `check-sub2api-compat.py` 每次会拉取上游的 8 个测试文件，并以 `-race` 运行。
- 因此，按代码行数计算的比例会低估实际覆盖。

做法：

- 不为上游已经测过的通用转换重复写测试。
- 集中测试 `upstream.json` 中 `adapted_source_files` 的本地改动，以及网关边界：工具调用与工具结果往返、大整数、推理字段、合法拒绝、图片附件、流式与非流式的一致性。
- 使用脱敏的录制样例做表驱动测试。
- 不修改原样引入的文件，不拆分大文件。

## P11 CI 接入 lint 和漏洞扫描

Linux CI 和 `make lint` 使用 golangci-lint v2.15.0，仅启用 govet、staticcheck、errcheck、ineffassign。[来源排除配置](../../backend/.golangci.yml)逐项标出上游文件；[初始告警清单](../acceptance/GO-LINT-BASELINE.md)记录 1,289 条存量。修改行上的告警会阻塞 CI，已用临时无效赋值验证。

govulncheck v1.10.0 在 Go 1.27.3 上报告标准库 GO-2026-6859（net/http HTTP/1 服务端可能崩溃）可达。工具链已升级到 Go 1.27.4（go.mod `toolchain`、Dockerfile），复扫结果为调用可达漏洞 0 项，CI 漏洞扫描已改为阻塞。golang.org/x/net v0.60.0 另有 GO-2026-6860、GO-2026-6866 两项仅模块级命中，受影响的包未被导入，当时未升级依赖。

PR #25 的 Linux CI 在 Go 1.27.4 上检出 4 项可达的标准库漏洞（GO-2026-7052、GO-2026-7051、GO-2026-7049、GO-2026-7038）。将 `go.mod` 工具链与 Docker 构建镜像同步升级到 Go 1.27.5，并将现有 `golang.org/x/net` 升至 v0.64.0。本地使用 govulncheck v1.10.0 执行 `govulncheck -show verbose ./...`，标准库与模块均无命中。扫描仍阻塞 CI。

## P12 计划文档状态盘点

现状：`docs/architecture/README.md` 中的状态与各计划文档本身不一致。例如 README 把分组联动计划标为“待实施”，而 `GROUP-LIFECYCLE-ALIGNMENT-PLAN.md` 自己写的是“已实施、审查并部署”。后来的维护者或 AI 助手很容易被误导。

做法：P2 完成后，逐份核对计划与代码、验收记录，更新 README 中的状态。已完成的计划附上验收记录链接，不删除历史内容。本文已列在 README 的计划索引中。

### 2026-12-09 核对结果

基线为 PR #16 合并后的 `origin/main 62b7ea7`。盘点 34 份：所有 `*PLAN*.md`，以及账号同步/发布/引导、目录迁移、部署交付、系统安装、TeleAgent 交接、M1–M7 与统一模型迁移文档。`MODULES.md`、`RUNTIME.md`、`ENGINEERING.md`、`GATEWAY-CAPABILITIES.md`、`UNIFIED-MODELS-CONTRACT.md` 是持续维护的职责/契约/能力规范，不另算实施计划；`sub2api-platform-expansion/UPSTREAM.md` 是来源清单。README 是索引。

表内“文档自述”及“README 状态”保存盘点前口径。代码提交证明实现存在；历史验收只证明记录当时的范围。计划自述部署而缺少验收或提交中的对应部署证据时，列为“部署待核实”；没有把它改判为“未部署”。本次没有运行代码、CI 或真实上游，也没有查询当前部署。

索引中 7 项需改正：账号同步、目录同步、分组联动、模型能力六类修复、思考控制、协议对齐、全局统一模型。计划首述另有 2 项需更新理解：部署首轮之后已有发布交付；本改进计划的 P9/P10 及转换修复已合并。其他项目保留既有范围，补足部分完成及证据缺口。

| 文档 | 文档自述状态 | README 状态 | 核实后状态 | 依据 |
|---|---|---|---|---|
| [ACCOUNT-EGRESS-PROXY-PLAN.md](ACCOUNT-EGRESS-PROXY-PLAN.md) | 首版交付及 schema 15 页面已实现 | 未收录 | 已实现；首版隔离验收完成；独立页面完整验收、真实出口及部署待核实 | `8b5861a`，`egress/transport.go`、`storage/egress.go`；[首版验收](../acceptance/ACCOUNT-EGRESS-PROXY-2026-11-30.md) 仅覆盖 13→14 和模拟出口，缺 schema 15 页面完整执行与部署记录 |
| [ACCOUNT-MODEL-PUBLICATION.md](ACCOUNT-MODEL-PUBLICATION.md) | 全平台实施、同步后发布 | 未收录 | 实现及测试在主线；全平台验收执行、真实同步与部署待核实 | `27a57a6`、`04e2f02`，`storage/published_models.go`、`server/account_model_publication_test.go`；缺通过记录及版本对应的部署记录 |
| [ACCOUNT-MODEL-SYNC.md](ACCOUNT-MODEL-SYNC.md) | Qoder 首批；文末隔离 HTTP/浏览器通过 | Qoder 首批 | 已扩展为多平台同步；隔离验收有文内记录；真实同步及部署待核实 | `27a57a6`，`catalog/account_discovery.go`、`storage/account_model_snapshot.go`；文末结果，缺独立真实同步/部署记录 |
| [ACCOUNT-ONBOARDING-REDESIGN.md](ACCOUNT-ONBOARDING-REDESIGN.md) | 已实现、隔离验收；未部署 | 未收录 | 已实现并完成隔离验收；真实授权及后续部署待核实 | `d360150`、`70e7fa0`、`780e9ee`；[验收](../acceptance/ACCOUNT-ONBOARDING-2026-11-18.md) 记录 22 项浏览器场景，缺真实授权与后续部署记录 |
| [API-KEY-GROUP-ENFORCEMENT-PLAN.md](API-KEY-GROUP-ENFORCEMENT-PLAN.md) | 2026-11-22 已实施、隔离验收；待部署 | 未收录 | 已实现，文内隔离验收通过；部署待核实 | `04e2f02`，`storage/users.go`、`server/key_first_call_test.go`；缺本功能对应部署记录，不能借用前一天分组联动的自述 |
| [CLIENT-COMPACTION-PLAN.md](CLIENT-COMPACTION-PLAN.md) | 2026-12-03 已实现、隔离 Pi 通过；正文称已部署 | 未收录 | 已实现，文内记录隔离回放；部署与 Body Timeout 原因待核实 | `8b5861a`，`config/model_recommendations.go`、`scripts/pi/compaction-session-check.mjs`；缺独立部署证据和 Body Timeout 复现 |
| [CLIENT-TOOLS-ROUTING-PLAN.md](CLIENT-TOOLS-ROUTING-PLAN.md) | 2026-12-04 已实施并部署 | 未收录 | 已实现；Kiro 指定型号真实验收与历史部署有记录；新型号全平台验证待核实 | `8b5861a`，`catalog/unified_routing.go`、`server/new_model_tools_test.go`；[Kiro 验收](../acceptance/KIRO-OPUS-TOOLS-VISION-2026-12-04.md) 仅证明所测型号；缺全平台新型号真实闭环 |
| [CODEX-SEARCH-PLAN.md](CODEX-SEARCH-PLAN.md) | 目标与实施计划，无首行状态 | 未收录 | 已实现、隔离及限定真实闭环完成，历史部署有记录；ChatGPT 原生 alpha 真实权限待核实 | `b2c4364`，`server/alpha_search.go`；[验收](../acceptance/CODEX-BUILTIN-SEARCH-2026-11-28.md) 记录 Codex/Kimi 外部搜索；缺 ChatGPT 原生 alpha 实测 |
| [CONSOLE-FIRST-CALL-PLAN.md](CONSOLE-FIRST-CALL-PLAN.md) | 三批行为；首批浏览器结果 | 未收录 | 三批实现存在，部分隔离验收有记录；整体三批验收与部署待核实 | `04e2f02`，`server/key_use.go`、`scripts/console-first-call-smoke.cjs`；缺统一三批通过报告及部署记录 |
| [DEPLOYMENT-DELIVERY.md](DEPLOYMENT-DELIVERY.md) | v0.3.3 发布、下载、本机迁移升级完成 | 未单列 | 已完成，保留原验收范围；ARM 真机与公网证书未验收 | `9a1c488`，`deploy/install.sh`；[交付验收](../acceptance/DEPLOYMENT-DELIVERY-2026-11-02.md) 的公开发布、本机最终状态 |
| [DEPLOYMENT-PLAN.md](DEPLOYMENT-PLAN.md) | D1–D4 隔离完成；GitHub 发布未执行 | 未单列 | D1–D4 完成；后续 v0.3.3 已发布并本机迁移；公网 ACME、ARM 真机仍未验收 | `9a1c488`，`deploy/panelctl.py`；[首轮](../acceptance/DEPLOYMENT-2026-11-02.md)、[后续交付](../acceptance/DEPLOYMENT-DELIVERY-2026-11-02.md) 记录正式发布、本机迁移与升级 |
| [EXTERNAL-SEARCH-POOL-PLAN.md](EXTERNAL-SEARCH-POOL-PLAN.md) | 文末记实现、隔离浏览器及 schema 17 迁移通过 | 未收录 | 已实现，文内记录隔离验收；真实服务商与部署待核实 | `8b5861a`、`07840b3`，`storage/search_pool.go`、`websearch/brave.go`；缺真实三家服务及发布版本的验收记录 |
| [EXTERNAL-WEB-SEARCH-PLAN.md](EXTERNAL-WEB-SEARCH-PLAN.md) | 独立入口、Pi、隔离与真实联网通过 | 未收录 | 第一版已实现，文内真实 Pi 记录；生产部署待核实 | `afdc910`，`websearch/deepseek.go`、`scripts/pi/codearts-web-search.ts`；首段记录隔离实例一次真实搜索 448 ms；缺正式实例版本与入口验证 |
| [GROUP-LIFECYCLE-ALIGNMENT-PLAN.md](GROUP-LIFECYCLE-ALIGNMENT-PLAN.md) | 2026-11-21 已实施、审查并部署 | 待实施 | 已实现，文内隔离验收完整；部署待独立核实；旧全局密钥规则已被强制分组计划取代 | `04e2f02`，`storage/groups.go`、`storage/group_lifecycle_test.go`；文末验收及后续 [强制分组计划](API-KEY-GROUP-ENFORCEMENT-PLAN.md)；缺独立部署记录 |
| [GROUP-MODEL-DIRECTORY-PLAN.md](GROUP-MODEL-DIRECTORY-PLAN.md) | 实施及验收要求，无首行状态 | 未收录 | 实现和测试已入主线；测试执行、浏览器与部署待核实 | `04e2f02`，`catalog/published_directory.go`、`server/account_model_publication_test.go`；缺结果记录 |
| [IMPROVEMENT-BACKLOG-PLAN.md](IMPROVEMENT-BACKLOG-PLAN.md) | 初查 2026-12-08；P5/P11 待远端验收，P9/P10 待测 | 优先级、约束及进度索引 | 持续待办；P9/P10 及两个转换修复已合并；P5/P11 已合并，远端 CI 未读取 | `137c7b4`、`d26884e`、`8a48567`、`13fcaa7`、`2dbcf3f`；PR #15 `89a258b`、PR #16 `62b7ea7`；[P8 基准](../benchmarks/STATE-WRITE-2026-12-09.md)、[issue 核查](../acceptance/ISSUE-1-CODEARTS-2026-12-09.md)；CI 结论仍缺运行结果 |
| [INTERNAL-UPSTREAM-LAYOUT.md](INTERNAL-UPSTREAM-LAYOUT.md) | 设计已审查；尚未迁移 | 目标布局及 OfficeAce 首批 | 设计已审查、尚未实施首批迁移 | `37015be`、`efeb1bc`，OfficeAce 仍在 `backend/internal/officeace/`；目标 `backend/internal/upstream/officeace/` 不存在 |
| [MIGRATION.md](MIGRATION.md) | M1–M7 已完成，单实例多用户 | M1–M7 已完成 | M1–M7 在所选单实例范围已完成，多实例不在已完成范围 | `aa53f6c`、`04e2f02`，`gateway/admission.go`、`access/users.go`；[M5](../acceptance/STRUCTURE-M5-COMPLETE-2026-11-02.md)、[M7](../acceptance/STRUCTURE-M7-COMPLETE-2026-11-02.md) |
| [MODEL-CAPABILITY-REPAIR-PLAN.md](MODEL-CAPABILITY-REPAIR-PLAN.md) | R1 撤回文件仓库；R2–R6 实现、部分真实受阻；未部署 | R1–R6 待分批实施 | 实现和隔离验收完成；真实验收部分完成、专项部署待核实 | `c465949`，`server/attachment_input.go`、`catalog/source_capabilities.go`；[R1](../acceptance/FILES-R1-REMOVAL-2026-11-07.md)、[R2](../acceptance/SOURCE-CAPABILITIES-R2-2026-11-07.md)、[R3](../acceptance/MESSAGES-HISTORY-R3-2026-11-07.md)、[R4](../acceptance/QODER-TOOLS-R4-2026-11-07.md)、[R5](../acceptance/SOURCE-HEALTH-R5-2026-11-07.md)、[R6](../acceptance/CLIENT-METADATA-R6-2026-11-07.md)；缺两个 404 来源、R5 四项及 R6 七项复验 |
| [MODEL-CATALOG-SYNC-PLAN.md](MODEL-CATALOG-SYNC-PLAN.md) | P1–P4 已实施、本地部署通过 | 待实施 | P1–P4 已实现，文内隔离验收通过；部署待独立核实 | `04e2f02`，`catalog/refresh.go`、`storage/catalog_partition.go`、`app/catalog_restore_http_test.go`；缺候选版本对应的部署和恢复记录 |
| [MODEL-PRICING-FALLBACK-PLAN.md](MODEL-PRICING-FALLBACK-PLAN.md) | 已实施、隔离三个 402→200，按 0.0024 USD 结算 | 未收录 | 已实现，隔离结果在正文；真实结算及部署待核实 | `04e2f02`，`storage/pricing.go`、`server/pricing_fallback_test.go`；缺实际费率、真实结算及部署记录 |
| [RATE-LIMIT-SETTLEMENT-PLAN.md](RATE-LIMIT-SETTLEMENT-PLAN.md) | 2026-11-21 规则已采用并部署 | 未收录 | 规则及测试已入主线；部署待独立核实 | `04e2f02`，`access/budget.go`、`storage/consumer_billing.go`、`server/rate_limit_billing_test.go`；文末记 v0.4.23-local 部署，缺独立部署验收记录 |
| [REASONING-CONTROL-PLAN.md](REASONING-CONTROL-PLAN.md) | 首批与 52 来源扩展、真实和部署通过；12/06 补声明档位 | 七个来源、未部署 | 首批与 52 来源扩展已实现并有真实/部署记录；全平台扩展未完成 | `b2c4364`、`97c7c7b`，`provider/reasoning_sources.json`、`server/reasoning.go`；[首批](../acceptance/REASONING-CONTROL-2026-11-27.md)、[扩展](../acceptance/REASONING-CONTROL-R4-2026-11-27.md)、[部署](../acceptance/REASONING-CONTROL-DEPLOY-2026-11-27.md) 记录 52 项目录、六次线上生成及 Pi；声明档位不等同实测 |
| [RESPONSES-FAILURE-PLAN.md](RESPONSES-FAILURE-PLAN.md) | 2026-12-04 模拟 ChatGPT 两入口验收 | 未收录 | 已实现，文内隔离结果；真实与部署待核实 | `8b5861a`，`providerhttp/responses_error.go`、`server/responses_failure_test.go`；[发布清单](../acceptance/WORKBUDDY-RELEASE-INVENTORY-2026-12-06.md) 明列本计划未纳入，不能据该发布认定部署 |
| [SUB2API-CONCURRENCY-USAGE-PLAN.md](SUB2API-CONCURRENCY-USAGE-PLAN.md) | 2026-11-21 保留前两项，撤回断开后有界读取 | 含实现与回归入口 | 预算/并发分离与部分用量已实现；完整执行验收与部署待核实；有界读取已撤回 | `04e2f02`，`storage/budget.go`、`server/native_partial_usage_test.go`、`gateway/completions_test.go`；缺完整执行记录，测试存在不等于本次重跑 |
| [SUB2API-MODEL-METADATA-PLAN.md](SUB2API-MODEL-METADATA-PLAN.md) | 五来源隔离通过；实例迁移、部署、Pi 同步待完成 | 未收录 | 源码与隔离部分完成；迁移、部署和 Pi 生效待核实 | `afdc910`，`catalog/client_references.go`、`scripts/migrate-teleagent-policies.py`；[限额记录](../acceptance/TELEAGENT-LIMITS-2026-11-23.md) 称当前部署已保存策略，与计划冲突；缺迁移恢复和 Pi 配置读回 |
| [SUB2API-PLATFORM-EXPANSION-PLAN.md](SUB2API-PLATFORM-EXPANSION-PLAN.md) | P0–P6 工程/隔离逐批通过；多项真实、原生系统和发布待完成 | 未收录 | 工程及隔离交付完成，整体部分完成；真实账号各模式、跨系统及发布部署待核实 | `dcddb55`，`app/platforms/adapters.go` 及各平台包；[P6 汇总](../acceptance/SUB2API-PLATFORM-P6-2026-11-16.md) 记录 Pi 签名限制、ARM 失败和 Windows 未原生执行；TypeSafe 独立目录明确跳过 |
| [SUB2API-PROTOCOL-ALIGNMENT-PLAN.md](SUB2API-PROTOCOL-ALIGNMENT-PLAN.md) | 已实现、本地验收及部署；未推送发布 | 待实施 | 已实现、隔离验收和历史本机部署通过；源码已在主线，真实推理未验收 | `a54f274`，`server/native_protocol.go`、`providerhttp/native.go`；[验收](../acceptance/SUB2API-PROTOCOL-ALIGNMENT-2026-11-17.md) 记 v0.4.17-local 本机部署 |
| [SYSTEM-SERVICE-INSTALL.md](SYSTEM-SERVICE-INSTALL.md) | 已完成，随 v0.3.5 发布 | 未单列 | 已实现、隔离系统服务验收及 v0.3.5 发布完成；不代表当时本机已改系统服务 | `9fdcbb0`、`54a4684`，`deploy/install.sh`；[验收](../acceptance/SYSTEM-SERVICE-INSTALL-2026-11-03.md) 明确当时本机仍为用户服务，ARM 真机未验收 |
| [TARGETED-REFACTOR-PLAN.md](TARGETED-REFACTOR-PLAN.md) | 2026-12-02 三步已实施、隔离通过 | 已完成、隔离通过 | 三步已实现及隔离验收完成；未据此宣称生产验收 | `8b5861a`，`config/unified_models.go`、`tools/check_architecture.py`；[验收](../acceptance/TARGETED-REFACTOR-2026-12-02.md) 覆盖升级、档位、路由与依赖检查 |
| [TELEAGENT-LOGIN-DESIGN.md](TELEAGENT-LOGIN-DESIGN.md) | 2026-11-05 自动交接已实现；真实认证与 Windows 待验收 | 未收录 | 自动交接及隔离验收完成；真实认证、远程 HTTPS、桌面跨平台与部署待核实 | `6e8a6cd`，`scripts/teleagent-login.mjs`；[连接器验收](../acceptance/TELEAGENT-CONNECTOR-2026-11-05.md) 使用官方接口 fixture；缺真实登录→身份→调用及 Windows/macOS 证据 |
| [UNIFIED-MODELS-MIGRATION.md](UNIFIED-MODELS-MIGRATION.md) | U1–U6 与隔离升级恢复完成；生产部署未验收 | 经主计划引用，未单列 | 配套迁移矩阵已实现并隔离验收；生产 10→11 执行待核实 | `2aa8095`，`storage/model_migration.go`、`deploy/tests/test_schema_recovery.py`；[U2](../acceptance/UNIFIED-MODELS-U2-2026-11-05.md)、[U6](../acceptance/UNIFIED-MODELS-U6-2026-11-05.md) 覆盖七种中断布局；缺生产迁移执行记录 |
| [UNIFIED-MODELS-PLAN.md](UNIFIED-MODELS-PLAN.md) | U1–U6 隔离完成，双平台真实通过；未发布部署 | U1–U6 完成；未发布部署 | U1–U6 完成、限定真实通过；后续已有线上共享名称记录；最初生产迁移及正式发布待核实 | `2aa8095`，`catalog/unified_routing.go`、`storage/unified_admission.go`；[U6](../acceptance/UNIFIED-MODELS-U6-2026-11-05.md)、[双平台真实](../acceptance/UNIFIED-MODELS-LIVE-2026-11-05.md)、[11/27 线上记录](../acceptance/REASONING-CONTROL-DEPLOY-2026-11-27.md)；缺最初 10→11 生产迁移记录 |
| [WORKBUDDY-RETRY-AND-HEALTH-PLAN.md](WORKBUDDY-RETRY-AND-HEALTH-PLAN.md) | 1–3 完成、6 部分、4–5 待启动；2026-12-06 已部署 | 未收录 | 1–3 已完成，6 部分完成，4–5 未启动；历史部署已核实 | `92bd562`、`6a6960c`；[健康验收](../acceptance/WORKBUDDY-HEALTH-2026-12-06.md)、[性能](../acceptance/HISTORY-STORAGE-BASELINE-2026-12-06.md)、[部署](../acceptance/LIVE-WORKBUDDY-2026-12-06.md#部署) 记录 2026-12-06 本机升级 |

## P13 已确定的功能待办

| 事项 | 说明 |
|---|---|
| 积分刷新遗留问题 | 已取消领取目标的过时读取，复核失败保留旧值，其他账号可继续刷新。 |
| 领奖改为后台任务 | 已实现并通过假平台及中英文浏览器冒烟：[手动批量任务](../DAILY-REWARDS.md#手动批量任务)串行执行，切页返回可恢复进度；沿用原锁域，未真实领奖。 |
| 积分持久化 | [C1–C3 已部署](CREDIT-SNAPSHOT-PERSISTENCE-DESIGN.md#c3-实施记录)：随账号保存，已验证同版本兼容、身份隔离和三档写盘开销。重启后仅管理员账号页使用旧值，按当前页逐个复核。 |
| OfficeAce 端点报错 | 已修复权限发现重复拼接 `/v2`。假权限响应、目录和推理请求已覆盖；生产报错时的原始端点仍待核实。 |
| 请求超时 | 在面板中改为 1800 秒，属于运维操作，不改代码 |
| 搜索配置 | 在面板中添加第二个搜索服务，默认改为“自动”。代码改进见 `feat/search-fetch` |

## P14 Kiro 等响应头超时（已部署，最终期限待定）

优先级：**中**。状态：PR #18 已并入生产基线，生成响应头期限暂定 120 秒，其他 Kiro 请求仍为 30 秒。短超时假上游已复现原分类缺陷并验证修复；真实故障原因与最终数值待核实。

### 2026-12-09 现象

本次事故报告的生产版本为 `v0.5.7`。只读核对当日 21:09–21:23（UTC+8）的服务日志，唯一 Kiro 账号的 `opus-4.8`、`opus-5.5`、`sonnet-5.5` 共出现八次 `upstream_attempt_failed`，`error_class=deadline`，`duration_ms=30001–30008`，`decision=backoff`。客户端另报告过 `Kiro 网络请求失败（response_header_timeout）`，随后同类请求自行恢复。

另有三个非 30 秒耗时，原日志分类应分别保留，不能都记为 deadline：

| duration_ms | 实际型号 | error_class | decision | 尚未确定的原因 |
|---:|---|---|---|---|
| 11246 | opus-4.8 | canceled | stop | 谁触发取消、为何取消 |
| 15314 | opus-4.5 | canceled | stop | 谁触发取消、为何取消 |
| 88618 | opus-5.5 | deadline | backoff | 哪一层期限到期，是否包含建立连接等阶段 |

此外有四次 400（`error_class=bad_request`、`decision=stop`）：Opus 5.5 一次 4775 ms，Opus 4.5 三次 512、513、456 ms，约 0.5–4.8 秒。现有事件没有错误码，原因未知。400 表示已收到上游拒绝，与未收到响应头的超时分别调查。本节不保存账号 ID、密钥、请求正文或上游 URL。

### 源码事实与未复现的推断

[kiro/client.go](../../backend/internal/kiro/client.go) 在修改前的 `New`（基线 `5263ddb` 第 47 行）将 Transport 的 `ResponseHeaderTimeout` 固定为 30 秒，独立于网关逻辑请求总期限。Opus 长时间思考时，首个响应头可能超过 30 秒才到达，这是待验证的解释；现有日志也不能排除出口或代理停滞，不能据此断言模型思考就是根因。

[provider/transport_error.go](../../backend/internal/provider/transport_error.go) 原有分类可识别不带 deadline 语义的 `response_header_timeout`；但本次真实 Transport 假服务测试发现 Go 响应头超时还匹配 `context.DeadlineExceeded`，原构造器会先给出普通 timeout，现已提前识别底层响应头超时。[server/event_log.go](../../backend/internal/server/event_log.go) 修改前的 `failureClass` 又先检查 `context.DeadlineExceeded`、随后检查 `net.Error.Timeout()`，二者均返回 `deadline`，且均早于通用 `provider.TransportError` 分支。因此这批日志中的 deadline 不能单独区分响应头等待、请求总期限或其他网络超时；88,618 ms 也不能直接归因于该 30 秒设置。

### 原候选改动与测量前提

1. **仅放宽 Kiro 的响应头等待。** 数值先用一次授权的真实 Opus 请求测得首个响应头到达时间再定。测量要能观察当前 30 秒之后的首头，使用隔离诊断入口或仅该次请求的临时 Transport 参数，约定总期限；不直接放宽生产或其他平台。分别记录连接、TLS、写请求结束与响应头时间，不记录凭据或正文。一次样本只支持临时候选值；若连诊断期限内也无响应头，应继续定位链路，不能无依据继续调大。
2. **增加日志分类 `header_timeout`。** 在取消和明确的父请求到期判定之后，优先识别 transport 的响应头等待超时，再归入通用网络超时。用合成错误分别覆盖 header timeout、客户端取消、总 deadline、连接超时；只改日志，不改变重试、冷却、健康和客户端状态码。
3. **在 `upstream_attempt_failed` 增加可选 `code`。** 仅记录本项目定义且受限的 `provider.Error.Code` 等码值，没有时省略；不得使用原始 err、任意上游码文本、URL、响应正文或搜索词。用 400 与缺少 code 的夹具验证字段及脱敏，便于后续区分四次 400 的具体原因。

### 本批交付与剩余验收

- `failureClass` 已增加 `header_timeout`，明确的 Transport 响应头超时先于通用 deadline；取消仍优先。保留原错误链，未改重试、冷却、HTTP 状态。普通 deadline、连接错误、代理失败沿用原分类。
- `upstream_attempt_failed.code` 接受受限的 provider Code，以及 CodeArts 适配器已知业务码；空值、超过 64 字符或不符合 `[A-Za-z0-9_.:-]` 时省略。
- Kiro 使用两个持久 Transport：生成暂定 120 秒、非生成 30 秒；两者都经过现有代理绑定。显式注入的测试/调用方 HTTP 客户端继续生效；更短的请求 ctx 期限优先。
- 操作者按[手动测量方法](../KIRO.md#手动测量本机网关)运行[脚本](../../scripts/kiro-first-byte.py)，提供一份 HTTP 200 样本：网关响应头 5492.759 ms，首 SSE data 5492.889 ms，结束 106914.652 ms。无法据此确定 Kiro 直连首头耗时或调整超时值。
- 本地验证覆盖响应头超时分类、code 白名单、原重试决定、生成与控制请求分离、代理及 ctx 提前到期。

## P15 自定义上游渠道

2026-12-17，基于 [v0.5.18](../releases/V0.5.18.md) 完成 [A0–A4 本地验收](CUSTOM-CHANNELS-DESIGN.md#本地验收)，尚未发布。管理员可添加公网 HTTPS 直连的 OpenAI Chat Completions 渠道。预览和保存目录后，分组需同时勾选账号与固定来源。跟随全部及应用默认预设均不授权新渠道。

沿用 schema 18。旧版不能加载引用自定义来源的统一模型。隔离测试已验证两个分组在同名模型下的路由、停用后拒绝切换到未授权渠道及浏览器全流程。真实上游、内网接入、其他协议及普通用户自带密钥见[首版范围](CUSTOM-CHANNELS-DESIGN.md#首版范围)。

## P16 通用渠道管理

2026-12-17 完成 [A1–B2 本地验收和 C0 入口验证](CHANNEL-MANAGEMENT-PLAN.md#回退与验收记录)。管理员可以一次接入多把密钥、映射型号并授权指定分组，设置优先级和权重。schema 18 不变。自定义渠道仍使用 Chat Completions 上游。真实服务商验证、其他上游协议和插件见[分批计划](CHANNEL-MANAGEMENT-PLAN.md#分批交付)。

## P17 单实例网关压力与并发

2026-12-19 完成 [A1–A5 隔离压测、B 请求入口优化与 C 容量评估](../benchmarks/GATEWAY-LOAD-2026-12-19.md)。10–500 并发阶梯覆盖流式与聚合请求；另验收了慢读、断开、过载、限流换源、分组隔离和 5 分钟连续负载下的周期保存与重开计数。500 路是 16 个来源各 32 槽下的短时峰值。

已减少判空和授权投影的复制。集中结算时仍有同步账本等待；保留原同步提交、恢复契约和 schema 18。2026-12-21 在包含 P18 的候选版完成[两小时持续负载验收](../benchmarks/GATEWAY-SOAK-2026-12-21.md)：32 路共 182,944 次请求全部通过，240 次周期保存成功。正式实例的可持续容量待测。

## P18 用量账本同步组提交

2026-12-19 完成[恢复与提交契约](USAGE-GROUP-COMMIT.md)、本地实现和[隔离验收](../benchmarks/USAGE-GROUP-COMMIT-2026-12-19.md)。同时等待的结算每批最多 64 笔，保留 schema 18、逐条 JSONL 和同步确认。P17 与 P18 交替读写 131 笔未重扣。500 路短请求三轮对照中，流式终止帧到读完响应的 P95 中位数从 122.52 ms 降到 8.42 ms；未测生产磁盘。

2026-12-21 完成 v0.5.20 与 v0.5.21 本地包的[隔离升级、回退和再升级](../benchmarks/GATEWAY-SOAK-2026-12-21.md#受管安装与回退)。两版分别重放 384 笔未进主快照的结算，再交叉重启，63,648 个请求 ID 和 8 名用户各自的累计数均一致。

## 未覆盖范围

- P8 的测量来自本机合成状态。生产状态大小和生产请求的选号等待时间未知。
- 本次发布核对没有重新测量覆盖率。issue #1 的原笼统报错在当前版本未复现，具体能力校验见 P4。
- 除 Cline 的协议记录和模拟验收外，尚未确认其他平台的 `finish_reason: error` 行为。
- 前端可访问性、移动端体验、依赖版本是否过旧、`docs/` 下各平台文档，都没有检查。
