# 思考等级控制修改计划

日期：2026-11-27。状态：**R0–R3 首批通过；已接入五个平台的 52 个正常来源（47 个五档、5 个三档）；已部署 v0.4.25-local.20261127210000，见[交付记录](../acceptance/REASONING-CONTROL-DEPLOY-2026-11-27.md)**。实现、证据与使用说明见 [首批验收](../acceptance/REASONING-CONTROL-2026-11-27.md) 和 [R4 进展与 23 平台状态](../acceptance/REASONING-CONTROL-R4-2026-11-27.md)。 （2026-12-09 盘点：首批与 52 来源扩展已实现并有真实/部署记录；全平台扩展未完成；依据见[状态核对表](IMPROVEMENT-BACKLOG-PLAN.md#p12-计划文档状态盘点)。）

2026-12-06 更新：Pi 对精确来源另可展示已声明档位，准入和计量继续使用已验证契约。以下为首批历史设计。见 [ADR 0019](../adr/0019-declared-reasoning-capability.md)。

## 1. 结论与交付目标

采用“来源能力 → 请求意图 → 兼容来源路由 → 平台编码 → 客户端导出”的设计。参考 Sub2API 的能力元数据、协议字段处理和策略分层，继续使用本项目的目录、原子准入与用量体系。

首批交付应同时满足以下结果：

1. Pi 能对 `teleagent/cn/chat-flash`、`mobileclaw/cn/glm-5.3` 选择 `low/high/max`，实际出站参数与选择一致。
2. 开启受控模式的共享名称只路由到支持所选档位的来源；重试、粘性会话和备用路径均不能绕开约束。
3. 面板显示来源支持的档位、能否关闭思考、证据和验证日期；管理员可为已受控模型设置“跟随上游”或缺省档位。客户端显式请求优先。
4. 受控路径中不支持的显式控制在发送上游前返回明确错误。管理员未设置新默认值时，没有控制参数的旧请求保持原行为；未迁移来源保留原协议边界。
5. 能追溯客户端请求值、策略处理值、实际发送值和最终来源；这些记录不冒充上游内部实际计算强度。

不采用全模型 `reasoning: true`、按名称猜档位、全局 `xhigh → max`、给提示词追加“多思考”或仅增加页面下拉框的方案。它们无法保证参数被实际来源处理。

## 2. 当前证据与设计边界

### 2.1 本项目的缺口

- [provider.Model](../../backend/internal/provider/provider.go) 已区分来源、协议、图片和工具能力，尚无统一思考控制契约。
- [客户端生成器](../../scripts/connect-client.py) 的 Pi 启动与同步路径没有生成 `reasoning`、`thinkingLevelMap`。客户端选了高档位不代表请求中已有该参数。
- [ModelPlan](../../backend/internal/catalog/routing.go) 已用于候选来源收窄；[storage 选号](../../backend/internal/storage/pool.go) 在同一临界区复核权限、实际型号与占位。新控制必须接入此路径。
- [通用 Messages 转换](../../backend/internal/protocol/anthropic_thinking.go) 目前拒绝 adaptive、预算和 `output_config.effort` 映射；原生 Messages 路径须另行判断，不能全局解除限制。
- [模型策略](../../backend/internal/config/model_policy.go) 已有摘要思考开关，但没有普通请求的思考等级策略。摘要开关不能复用为全局推理开关。
- 当前源码 `storage.StateVersion = 12`。后续迁移基于实施时的实际版本，不照搬旧文档中的 schema 10。

### 2.2 2026-11-27 真实请求结果

下表来自本次会话已完成的真实网关调用，不是本计划实施后的验收。使用明确来源 ID，没有跨平台共享名称回退。

| 来源 | default / low / high / max | minimal / medium / xhigh / none | 非法字符串、对象类型 | `thinking.type=disabled` | 设计结论 |
| --- | --- | --- | --- | --- | --- |
| `teleagent/cn/chat-flash` | 接受并完成 | 400 | 400 | 400 | 首批发布 low/high/max；不开放关闭 |
| `mobileclaw/cn/glm-5.3` | 接受；low 提高输出预算后完成 | 400 | 400 | 400 | 首批发布 low/high/max；不开放关闭 |
| `trae/cn/glm-5.3` | 接受并完成 | 全部接受 | 全部接受 | 接受且仍有思考 token | 等级控制未证实；暂不发布可控能力 |

共 35 次生成入口请求：20 次 HTTP 200（19 次完整、1 次截断）、14 次 HTTP 400、1 次 HTTP 502。502 来自旧 Trae 槽位 `custom_model_tokenpony_glm_5_3`；随后换用实际来源完成矩阵。MobileClaw low 首次输出上限 1024，改为 2048 后完成。

TeleAgent 和 MobileClaw 的证据表明接口接受并校验档位参数；没有测定各档位的质量、时延或计算量差异。单次 reasoning token 数不单调，不能据此承诺 high 比 low 消耗更多。Trae 的行为与忽略参数或回退默认一致，不能推定整个 Trae 平台永远不支持。

原始本地记录位于 `artifacts/reasoning-levels-20261127/REPORT.md`、`results.json`，该目录不入库。部署版本未取得；当时工作区 HEAD `685dcfc` 不代表运行二进制版本。本节保留必要结论，使后续设计不依赖私有产物。

## 3. 从 Sub2API 借鉴什么

参考固定源码快照 `0f6671457132425d1b84f3d80536b53e02942424`，不将其称为最新版本。

| 源码依据 | 已有做法 | 本项目采用方式 |
| --- | --- | --- |
| [upstream_models.go](https://github.com/Wei-Shaw/sub2api/blob/0f6671457132425d1b84f3d80536b53e02942424/backend/internal/service/upstream_models.go) | 分开记录 reasoning、默认档位、支持档位，合并上游与公共元数据 | 借鉴字段分层；公开资料只作参考，不能证明代理通道可控 |
| [openai_reasoning_effort_policy.go](https://github.com/Wei-Shaw/sub2api/blob/0f6671457132425d1b84f3d80536b53e02942424/backend/internal/service/openai_reasoning_effort_policy.go) | 处理三类 effort 字段；映射后执行分组上限；支持拒绝或降档；保留原请求值 | 借鉴意图、策略、发送值分离；首批采用精确支持集合，不自动降档 |
| [domain/reasoning_effort.go](https://github.com/Wei-Shaw/sub2api/blob/0f6671457132425d1b84f3d80536b53e02942424/backend/internal/domain/reasoning_effort.go) | 映射可按模型约束 | 如后续引入映射，绑定精确来源和协议，显示映射结果 |
| [thinking_protocol.go](https://github.com/Wei-Shaw/sub2api/blob/0f6671457132425d1b84f3d80536b53e02942424/backend/internal/service/thinking_protocol.go) | 区分签名校验和必须回传历史思考块的协议 | 保留现有协议专属处理，档位改造不删除历史思考、签名或工具数据 |

Sub2API 的策略层能改写字段，并不意味着任意上游都执行该字段。我们有多来源共享名称，还必须完成能力过滤与原子选号。其基于名称的兜底、全局档位排序和默认超限降档不直接复制。

优先复用行为与测试案例；若直接迁入代码，固定来源版本、保留许可和既有第三方记录，不为几段规则引入整个服务或持久化体系。

## 4. 能力契约：明确来源、控制方式和证据

在 `provider.Model` 增加可选的 `ReasoningCapability`，由现有目录快照保存、发布。它描述实际接入通道，而非底模的理论上限。建议结构如下（字段是设计草案，非当前 API）：

```text
ReasoningCapability
  output: supported | unsupported | unknown
  controls[入口协议]
    status: supported | unsupported | unknown
    effort_levels: 精确允许集合
    disable: supported | unsupported | unknown
    budget: 可选，单位 token、范围及与输出上限的关系
    adaptive: supported | unsupported | unknown
    upstream_default: 可选，只描述已知上游默认值
    evidence: kind、reference、checked_at、adapter_revision
```

身份键为平台、scope/地区/套餐、上游精确 ID、入口协议及实际编码路径。同名底模走不同中转、Coding 端点或模型槽位时独立记录。账号同步模型继续使用既有 `SyncedOwners`；它只证明模型归属，不证明每个账号都支持同样档位。首批契约覆盖实际候选账号；已知账号差异时取候选账号支持集合的交集，证据不足保持未知。需要精细区分时另行扩展现有目录的账号能力投影，不能删除模型 owner 来伪造档位限制、影响普通聊天。

能力发布规则：

- `output=supported` 只代表能返回推理内容，不自动获得调档、预算或关闭能力。
- “本通道实测接受并校验”“本通道文档声明”“底模参考规格”“管理员限制”分别记录；管理页显示证据等级。
- 适配器能正确编码是发布前提。只有底模文档、公共 `reasoning:true` 或 HTTP 200 时仍为 `unknown`。
- 管理员可收窄能力，不能用普通设置把未知来源标成实测支持。首批两来源使用精确身份的版本化契约；来源身份、协议或适配规则变化时重新验证。
- 能力缺失与明确不支持区分；刷新失败沿用已有目录恢复规则，暴露验证日期，不在推理热路径查询外部文档或 models.dev。
- 上游默认值、网关缺省策略和 Pi 会话偏好分别存放，不能互相覆盖。

共享名称对已授权、启用且协议兼容的来源按档位取**可路由并集**：有一个确定支持 high 的来源即可提供 high，但该请求只能选这部分来源。临时冷却或并发已满不删除模型能力；它们影响当前可调度性。公开元数据不暴露账号身份或未授权来源。

## 5. 请求、策略与路由

### 5.1 只解析一次，保留缺省和显式关闭的区别

在现有协议解码阶段提取中立 `ReasoningIntent`，保留原字段和 presence；在选定实际来源后生成本次尝试专属的 `ReasoningPlan`。不在 SSE 回调或适配器内反复解码整个请求。

| 入口 | 识别内容 | 处理规则 |
| --- | --- | --- |
| Chat Completions | `reasoning_effort`；现有 `thinking` 扩展 | 按入口契约识别类型与组合，不静默删字段 |
| Responses | `reasoning.effort` | 保留 reasoning 对象的其他合法字段及既有转换语义 |
| Messages | `thinking.type`、`budget_tokens`、`output_config.effort` | adaptive + effort 可以是合法组合；预算与等级不是同一单位 |

省略参数表示沿用缺省行为；`none`、`thinking.disabled` 表示显式关闭，不能通过删除字段伪装成功。不把 `null` 统一解释成关闭；未迁移路径保留现有 null 行为，受控路径在协议契约中明确可接受形式。

相互冲突的字段在受控路径返回 400。原生协议允许的组合必须保留，不能以“出现两个字段”一律拒绝。预算只能在有明确模型规则时转换，禁止编造统一 low/medium/high token 表。

### 5.2 兼容迁移与可设置项

在现有 `config.ModelPolicy` 下增加可选 `reasoning_policy`，由原管理保存流程持久化，避免第二套模型配置服务：

```json
{
  "reasoning_policy": {
    "mode": "validated",
    "default_effort": "high"
  }
}
```

- `mode` 缺省或 `legacy`：保持现有转发、拒绝与默认行为；不向新 Pi 导出器承诺等级控制。
- `validated`：对该公开名称或原始来源启用本文契约，只用明确兼容的来源。开启前预览可用档位和来源损失；有至少一个已验证候选才能启用。
- `default_effort` 缺省：跟随上游；只允许在 validated 模式设置。仅在本次请求没有任何显式思考控制时填入。
- 请求无控制且未配置默认档位时，不增加思考能力筛选，也不注入字段；只执行已有协议、权限和模型约束。界面展示的可控来源子集仅约束实际携带思考控制的请求。
- 客户端显式 effort、关闭、预算或 adaptive 均不被缺省档位覆盖。共享名称的缺省只解析一次，不在换来源时继承另一个来源的缺省；直接请求来源时才使用该来源策略。
- 客户端的默认偏好不改变上述服务端默认值。新版本不自动把所有旧模型切为 validated。

首批两来源及需要开放的共享名称在部署阶段显式启用 validated。旧的未知来源仍可按原规则使用；管理员看到“兼容转发，未承诺等级控制”。这避免把全目录尚未验证变成旧调用的全面拒绝。

首批不加入分组上限、模糊模型匹配和自动降档。以后确需费用策略时，在 access/storage 原事务中增加分组限制，默认超限拒绝；只能在明确接受的档位集合内降档，不能以全球排序生成上游不支持的值。

### 5.3 原子准入与每次尝试保持同一约束

```mermaid
flowchart LR
  A[协议解码与思考意图] --> B[模型策略与候选过滤]
  B --> C[原子复核权限、能力、预算并选号占位]
  C --> D[按实际来源编码]
  D --> E[既有上游执行与用量结算]
  E -->|允许重试| C
```

`ModelPlan` 仅作候选预筛。将所需档位/控制方式随既有 Admission 请求传入；storage 在已有锁内对当前已发布契约、权限和账号归属再次校验，并返回绑定不可变契约的实际来源。目录与契约走同一发布路径，不另建能力缓存或锁。

粘性会话也要通过本次能力校验。不允许在 high 来源不可用时退到未知/忽略参数的来源，不扩大原分组授权。源能力更新导致候选失效时，在原总尝试和总超时内重新准备；不能套一层新重试。

错误分开表达：

- 400：控制类型错误、冲突、该授权模型没有兼容档位或显式关闭不支持；带字段名、可用档位和稳定错误码。
- 403：沿用现有权限拒绝，不通过错误泄露未授权来源。
- 429/既有可用性错误：有兼容来源，但预算、并发、配额或健康暂不允许执行，沿用当前分类，不误报能力不支持。

确定性的本地控制错误不发起上游、不写来源冷却、不消耗上游尝试。上游参数拒绝按请求错误处理，不换号反复试同一个非法值。取消、释放、输出后禁止重放保持既有规则。

### 5.4 重试、摘要和历史数据

每次尝试从原始请求意图生成目标来源编码，不把上一次已转换的 JSON 当新输入。requested 值固定，sent 值随合法来源编码变化。

摘要继续走独立策略和预算：保留现有 CodeArts DeepSeek 的摘要豁免与禁思考行为，不能将用户 high 自动带到摘要。切换摘要模型时沿用 [summary_model](../../backend/internal/requestpolicy/summary_model.go) 的原型号控制清理，再按目标摘要契约准备；必须思考的来源不能注入 disabled。若配置要求禁思考而目标不支持，准备阶段明确失败或使用既有已授权备用选择，不能静默反转配置。

只调整本轮控制字段；原生签名、普通推理文本、redacted thinking、工具结果和大整数按既有协议契约保留。思考等级功能不新增签名修复重试。

## 6. Pi 与管理界面

### 6.1 使用 Pi 已有映射，不新增通用扩展

已检查本机 `@earendil-works/pi-coding-agent` 1.6.1 的 `docs/models.md`、pi-ai `models.js` 和 `api/openai-completions.js`：`thinkingLevelMap` 的 null 可隐藏档位，xhigh/max 需显式映射；OpenAI Completions 的 off 如无明确映射，可能仅省略 effort，不能表示关闭。

首批两个来源在 validated 模式下导出以下控制片段，其他已有模型参数继续由原生成器提供：

```json
{
  "reasoning": true,
  "thinkingLevelMap": {
    "off": null,
    "minimal": null,
    "low": "low",
    "medium": null,
    "high": "high",
    "xhigh": null,
    "max": "max"
  }
}
```

`/thinking` 应只显示 low/high/max。支持真实关闭的其他模型才能把 off 映射为其已验证关闭语义；不能对所有模型发送 none。未来预算型来源须另做 Pi 参数适配，不能仅设置 `reasoning:true`。

Pi 1.6.1 会把不可用的会话档位 clamp 到可用档位：上述映射下 medium 会变为 high、xhigh 会变为 max、off 会变为 low。网关收到的是调整后的值，不能声称已捕获原始 Pi 选择。同步预览和使用文档须提示这一行为；验收检查切模型后的实际显示与出站参数。若用户必须保留“显式非法档位报错”体验，再单独设计客户端扩展，不作为本批前置条件。

同时更新 `build_launch` 和 `sync_pi_models`，统一从 `/v1/models`、`/v1/client-profile` 的同一能力投影生成配置。明确 `compat.supportsReasoningEffort` 的生效值，不依赖名称猜测。旧 Pi 不支持上述映射时，生成器给出升级提示并保留原配置，不能只写 reasoning:true。

同步仅管理本网关所属的能力字段，维护生成字段归属以区分手工配置。能力被撤回时清理旧的自动生成声明；用户手工冲突提供预览并保持原值，服务端仍校验。保留其他 provider、凭据、默认模型及摘要设置；复用既有备份与写入机制。

### 6.2 界面与元数据

在现有模型/来源详情中增加“思考控制”，展示支持档位、关闭状态、控制模式、验证依据与日期。编辑区提供“兼容转发 / 已验证控制”和“默认：跟随上游 / 可用档位”，不创建独立设置页或给未知来源可用下拉框。

共享名称显示各档位可用来源数，启用预览说明会排除哪些来源；普通用户只能看到已授权聚合信息。未知能力显示“待验证”，Trae 当前样本显示“未证实等级控制”。

管理 DTO 通过 `api/admin.openapi.yaml` 生成；遵守 Vue 与旧 v-once DOM 的所有权边界。`claude_code` 的 effort/thinking 标志按 Messages 能力独立发布，不能因为 Pi Chat 路径通过就一并打开。

`/v1/models` 和 client-profile 增加可选 reasoning 控制元数据及契约版本。旧客户端忽略新字段；缺失新字段的旧服务不被解释成已支持。上游默认档位未知时留空，不使用支持列表第一项冒充默认值。

## 7. 23 个平台的推进范围

以下保留设计分类；R4 已新增码道与 WorkBuddy 的两个来源，最新逐平台结果见 [R4 实施记录](../acceptance/REASONING-CONTROL-R4-2026-11-27.md)。该表不构成全型号认证，具体档位以来源契约与验证为准。

| 平台 | 当前判断/路径 | 后续动作 |
| --- | --- | --- |
| CodeArts | 模型级原生参数；Messages 通用转换有限制 | 按精确型号核对原生字段与摘要开关，逐项发布 |
| WorkBuddy | Chat 请求保留扩展字段不等于上游处理 | 从模型元数据及原生请求确定支持集合后实测 |
| Trae | glm-5.3 接受非法参数，控制未证实 | 查原生请求与有效字段；取得反例对照前不发布 |
| Qoder | chat parameters 携带 effort/thinking | 核对 CLI 与代理内部型号映射，逐型号验证 |
| Kiro | 当前适配器拒绝显式 thinking/effort | 明确原生协议后修复适配器，再开放能力 |
| ChatGPT | Responses 编码已有 effort 路径 | 按实际账号模型目录核对集合、关闭和转换 |
| Claude | Messages 原生控制与 Chat 桥接不同 | 分开验证 adaptive、effort、预算及签名历史 |
| TeleAgent | chat-flash 已验证接受并校验 low/high/max | 首批精确来源，其他型号继续未知 |
| MobileClaw | glm-5.3 已验证接受并校验 low/high/max | 首批精确来源，不开放 off |
| OfficeAce | 特定 GLM 分支主动移除思考控制 | 保留现有兼容规则；找到原生支持证据后局部改造 |
| DeepSeek | 国内 API 路径需结合型号控制规则 | 验证档位与 thinking 开关组合、工具回传 |
| Zhipu | 普通 API 与 Coding 语义可能不同 | scope 分离建模，不跨套餐沿用映射 |
| Kimi | 模型/端点影响可关闭性与 effort | 分开验证普通 API、Coding 和模型代际 |
| MiniMax | API、M Plan 及模型能力分开 | 按实际入口核对档位和原生历史要求 |
| Gemini | googlewire 已区分 level 与 budget | 按精确版本替代宽泛假设，验证输出预算关系 |
| Antigravity | 使用 Google 转换并有自身预算转换 | 验证完整转换链，不能只看末端支持值 |
| Grok | Responses/Build 路径不同于公开 API 保证 | 测实际通道，不套用官方 API 全能力 |
| OpenCode | 可按目标采用不同协议 | 目录、目标协议和实际模型三者绑定 |
| CommandCode | 多协议目标；客户端宽泛声明不能作证据 | 从实际目录与请求构建来源契约 |
| Cline | 现有 Chat 通道 | 区分输出思考与可控档位，缺少证据保持未知 |
| Bedrock | 使用 Messages 编码 | region、模型 ID、账号权限及思考规则分别核对 |
| Vertex | 使用 Google 编码 | 按地区、精确型号与 Google 控制方式验证 |
| TypeSafe | 当前不提供本计划所需聊天推理入口 | 不导出思考控制，不为凑齐平台增加接口 |

具体实施依据见各平台适配器及 [app 注册表](../../backend/internal/app/app.go)。公开官方规格作为型号参考；只有经过本项目的实际编码路径验证后，才能升级来源控制状态。

## 8. 实施批次与修改位置

按 R0 → R1 → R2 → R3 串行完成首批可用功能；R4 扩展平台，单个平台受阻不阻塞已验证来源交付。

| 批次 | 修改范围 | 完成条件 |
| --- | --- | --- |
| R0：契约与策略 | provider 能力类型；config.ModelPolicy；catalog 快照/投影；storage schema 与恢复；管理 API | 缺失字段兼容；证据、默认、模式分离；旧请求夹具不变 |
| R1：请求与选号 | protocol、responsescompat、catalog.ModelPlan、gateway.Admission、storage.pool；平台编码 | 三入口意图可表达；两来源 Chat 控制完整；不兼容入口明确拒绝；原子复核、重试、摘要回归通过 |
| R2：Pi 和面板 | server/client_profile；scripts/connect-client.py；前端现有模型页；OpenAPI 类型 | 两来源及启用的共享名可导出；只显示可用档位；默认策略仅填缺省；旧配置安全保留 |
| R3：真实验收与交付 | 隔离候选服务、Pi 实际进程、授权真实来源、验收记录 | raw 与共享名称均通过；显示、入站、出站和最终来源一致；部署单独记录 |
| R4：其余来源 | 逐平台原生协议与契约；首先处理有明确字段的路径，Kiro/Trae 等单列修复 | 每个精确来源有通过、明确不支持或受阻结论；未通过不发布能力 |

相关文件起点：

- 契约与持久化：`backend/internal/provider/provider.go`、`config/model_policy.go`、`storage/catalog_partition.go`、`storage/store.go`。
- 请求与路由：`protocol/anthropic_thinking.go`、`responsescompat/`、`catalog/routing.go`、`gateway/admission.go`、`storage/pool.go`。
- 出站编码：`messagewire/messages.go`、`responsewire/responses.go`、`googlewire/request.go` 及各平台请求构造；通用层只持纯协议规则。
- 客户端与显示：`server/client_profile.go`、现有模型列表 handler、`scripts/connect-client.py`、`frontend/src` 中现有模型策略/来源页面、`api/admin.openapi.yaml`。
- 诊断：现有请求/尝试日志增加可选 requested、effective、sent、source、capability_revision；不存正文或逐帧写日志。首批不为该功能改造财务账本和历史计费。

新增文件只在已有包内承载实际规则与测试，不建立 reasoning 微服务、独立注册中心或另一个调度器。

## 9. 验收矩阵

| 场景 | 必须证明的行为 |
| --- | --- |
| 请求缺省、null、错误类型、冲突字段 | legacy 旧夹具不变；validated 类型与组合按入口规范处理；显式控制不被默认覆盖 |
| 两个首批模型 low/high/max | 捕获精确出站字段；流式和非流式完整结束；正文、reasoning 用量和工具信息不丢 |
| 首批两来源的 none、disabled、medium、xhigh | validated 模式本地拒绝且无上游调用；Pi 不展示这些选项；不将该限制扩大到其他型号 |
| 共享名称含可控与未知来源 | 只选兼容来源；粘性绑定、换号、临时故障均不逃逸；无兼容来源返回明确错误 |
| 准入时权限/能力发生变化 | storage 原临界区复核；无未授权来源、额外锁、泄漏租约或重复预留 |
| Messages 与 Responses | 合法原生组合保留；尚无映射的组合拒绝；签名、工具往返、大整数、拒绝内容保持 |
| 摘要与恢复 | 原摘要不继承用户档位；备用模型重新准备；输出后不重放；输出上限不被擅自提高 |
| Pi 同步及切换模型 | 新启动/现有配置均生效；旧会话 clamp 可见；实际流量匹配有效选择；旧版兼容提示正确 |
| 能力撤回与目录恢复 | 不保留过时自动声明；重启后契约和模式一致；刷新失败不扩大能力 |
| 管理页与用户权限 | 显示真实状态；默认只填缺省；普通用户无法改策略或看到未授权来源 |

隔离回归优先使用假上游断言具体请求、尝试次数与释放行为。按批次运行受影响 Go 包、启动器测试和 Pi 摘要测试；集成时执行 `make check`、`make architecture`，准入/共享状态改动执行 `make race`。按项目约定先构建前端，再运行直接 Go 命令；API 类型同步检查不能省略。前端交付需实际渲染并操作相关控件。

真实验收范围：首批两精确来源各测 default、low、high、max、非法值与关闭对照；同一来源再经 Pi 和已启用共享名称检查。优先用隔离假上游完成非法值门禁，真实对照仅做必要次数；固定合成题、足够输出预算、明确费用和重试上限。真实验证须显式开启测试入口，常规测试使用假上游。实施时记录候选构建版本、运行端口、模型来源、字段、结束原因、token 与受阻项，避免再次出现源码版本代替部署版本。

验收目标是控制链路正确及上游接受/校验。若要声称档位带来质量或成本收益，另做同题多样本统计，不能从本批少量调用推导。

## 10. 迁移与发布

持久化新增模式和默认值属于行为契约，实施时递增当前 schema（若基线仍为 12，则为 13）。旧状态迁移为 legacy、无 default_effort；不会自动启用新限制或新默认。新契约与目录一并恢复；配置保存失败保持原有严格/历史事务各自语义。

先完成隔离候选验收，再在实际部署中启用两个精确来源与指定共享名称，最后同步 Pi。发布前核对 PID、二进制、cwd、端口和状态路径，备份最新状态、账本与客户端配置；构建通过和源码修改不等于已经部署。

功能回退优先在新版本内恢复 legacy、清除本次默认值并撤回自动生成的客户端能力声明。旧二进制不能读取新增 schema；不改版本号、不用旧备份覆盖已轮转凭据或最新账本。若需要二进制降级，必须另行提供基于最新状态的受支持导出和财务/凭据保全方案。

首批完成标准：R0–R3 的实现、隔离检查、真实 Pi/共享路由证据和运维说明齐备。其余平台保留逐来源状态，不以“23 平台都已注册”宣称全部支持思考等级。

## 11. 首批落地说明（2026-11-27）

- 为遵守纯协议包的依赖边界，控制意图解析放在现有 `requestpolicy`；不在 `protocol` 增加 provider 依赖。
- 首批两个精确来源的可执行契约固定在 `provider.VerifiedReasoning`，目录发布其证据投影，storage 使用同一契约复核。未开放任意公共元数据或手工声明扩大能力；动态账号差异和更多协议的预算控制保留为 R4 工作。
- 日志使用 `reasoning_encoded` 表示已交给传输层的参数，不使用容易被误解为上游已执行的 sent 字段。
- 真正 Pi 调用暴露通用输出预算覆盖问题；新增受控配置将其限制在服务端给定上限内，legacy 配置保持原行为。
- 原部署未替换；当前真实证据采用候选代码经现有授权网关中继的链路，生产直接部署验收仍待发布阶段完成。

## 12. R4 首轮落地（2026-11-27）

新增 `deepseek-v4.1-flash`（CodeArts）与 `workbuddy/cn/deepseek-v4.1-flash` 的 Chat/Responses low、medium、high、xhigh、max。Messages 只开放已验证的原生 disabled 组合，尚未开放 effort 或 budget。具体范围与实测见 R4 验收记录。

关闭不是统一的 none 映射：码道的 none 请求仍产生思考 token，而 thinking.type=disabled 能关闭。因此能力契约新增可选 `disable_effort`，仅经过验证的 none 编码才让 Pi 显示 off；WorkBuddy 两种关闭方式均已验证。服务端不会把未知的 enable_thinking 布尔字段当成已验证的原生开关。

多来源能力改为逐入口求可路由并集，保留档位精确集合；请求/准入仍逐实际来源判定。共享模型编辑器显示各档位的兼容来源数，并按所选默认档位预览排除来源。Responses 桥接修复已解析请求遗漏服务端默认值的问题；legacy 请求行为不变。

R4 不是全平台认证：ChatGPT 本轮上游 429、Qoder 原始来源权限拒绝、Kiro/OfficeAce 特定通道缺少可执行控制，其他未取得可验证精确来源的适配器仍不发布可控能力。已有 R0–R3 证据继续有效。
