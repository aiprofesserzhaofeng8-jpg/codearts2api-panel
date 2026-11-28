# R4：新增两个来源及 23 平台状态

2026-11-27，基于 `685dcfc` 工作区候选版本。R4 首轮新增 CodeArts、WorkBuddy 的两个精确来源；连同首批 TeleAgent、MobileClaw，共四个来源开放思考等级。其他平台的源码路径已核对，当前仍有权限、上游配额或精确来源证据阻塞，未完成全型号认证。本次未部署。

## 续批结果

此前候选版本覆盖四个平台的八个来源。最新版本已扩展为五个平台 52 个正常来源，见 [全量接入与部署记录](REASONING-CONTROL-DEPLOY-2026-11-27.md)。TeleAgent 新增 `teleagent/cn/chat-pro` 和 `teleagent/cn/chat-flagship`。两个 Chat 来源逐一通过 low、medium、high、xhigh、max，完整返回 391，非法字符串均返回 400。实际 Pi 分别经候选共享名称发送 high，两次均完成并记录正确的最终来源。

| 来源 | 对照结果 | Pi 设置 |
| --- | --- | --- |
| chat-pro | 同题均答对。high 有 47 个思考 token，none 有 51 个。原生 disabled 返回 200，思考内容为 0 字符，用量未单列。Chat 已开放原生关闭 | 五档，隐藏 off |
| chat-flagship | none 和原生 disabled 均返回 400 | 五档，隐藏 off |
| chat-nano | 非法字符串返回 400。五档均完整返回正确答案，high、medium、xhigh 的 SSE 思考字段分别有 1354、367、407 个字符。Pi 经共享名称选择 high 并命中原始来源 | 五档，隐藏 off。high、none、原生 disabled 的思考内容分别为 1053、1087、1253 字符 |
| chat-lite | high 完整答对，思考内容 140 字符。对象类型返回 400，非法字符串先后在 45 秒和 65 秒超时 | 允许的字符串档位仍待确认 |
| MobileClaw cn/deepseek-v4.1-flash | 非法字符串返回上游 400。五档均返回 391 并正常结束，思考 token 分别为 20、18、17、18、21。none 和原生 disabled 均答对，思考 token 均为 0 | Chat 五档及 off |
| WorkBuddy cn/glm-5.4 | 非法字符串也完整生成答案 | 档位控制待证实 |
| Trae cn/glm-5.4 | 网关 402，上游业务码 1005 | 额度恢复后验证 |
| ChatGPT global/gpt-6.2-sol | 上游再次返回 429 | 限流解除后验证 |

项目启动器现从候选网关的 `/v1/client-profile` 读取共享模型配置，再启动实际 Pi。四平台均经此入口验证。TeleAgent chat-pro 和 MobileClaw glm-5.3 使用 high，CodeArts 使用 xhigh，WorkBuddy 使用 off。新增 MobileClaw DeepSeek 的 Pi off 命中指定来源，编码为 none，单次请求输出 2 token，其中思考 0 token。该来源的逐档结果见本地 `artifacts/reasoning-r4/mobileclaw-deepseek.jsonl`。Trae 的 `cn/custom_model_tokenpony_deepseek_v4_1_flash` 可读取 profile，非法档位返回 502，档位能力仍待确认。

关闭对照见本地 `artifacts/reasoning-r4/disable-followup.jsonl`，lite 类型对照见 `lite-object-control.json`。nano 与 lite 前次复测见本地 `artifacts/reasoning-r4/nano-lite-followup.jsonl`。nano 思考用量未单列，SSE 字符数仅用于确认思考内容存在。

本轮数据在本地 `artifacts/reasoning-r4/next-sources.jsonl` 和 `next-extra.jsonl`。上次的 27 次请求及其结果保留在下文。新增两项共享路径的真实 Pi 验证复用 `TestReasoningLiveViaAuthorizedGateway/teleagent`，用 `CODEARTS_TEST_TELEAGENT_MODEL` 选择具体型号。

## 如何使用新增来源

部署候选版本后，在模型策略中为下列原始来源或共享名称选择“已验证控制”；默认档位可保留“跟随上游”。然后使用原启动器或 `python3 scripts/connect-client.py pi --url http://127.0.0.1:10087 --sync-models` 同步。已有 `codearts-local` provider 必须指向该网关，网关密钥仍走原环境变量或既有配置。

| 精确来源 | Chat / Responses effort | 关闭方式 | Pi |
| --- | --- | --- | --- |
| `deepseek-v4.1-flash`，原始显式路径 `codearts/deepseek-v4.1-flash` | low、medium、high、xhigh、max | Chat/Messages 的 `thinking.type=disabled`；effort=none 不代表关闭 | 五个等级，不提供 off |
| `workbuddy/cn/deepseek-v4.1-flash` | low、medium、high、xhigh、max | Chat/Messages 的 `thinking.type=disabled`；Chat/Responses 的 effort=none | 五个等级及 off |
| `teleagent/cn/chat-flash`、`mobileclaw/cn/glm-5.3` | 保持首批 Chat low/high/max | 未开放 | low/high/max |

Messages 只新增已验证的 disabled 路径，不支持 effort、adaptive 或 budget。若为模型设置了普通请求默认 effort，Messages 没有可映射的默认等级时会拒绝请求；需要使用 Messages 原生 disabled 或保留“跟随上游”。平台字段 `enable_thinking` 没有本批编码契约，validated 路径明确拒绝。

`reasoning_policy` 是原始来源/共享名称各自独立的设置。共享模型能力按授权来源、入口协议和档位求可路由并集；medium 请求不会因为 TeleAgent 有 low/high/max 就路由给它。页面展示每个档位的兼容来源数，按当前默认选择预览排除来源。

## 实际修改与边界

- [能力契约](../../backend/internal/provider/reasoning.go) 新增两个精确来源，继续绑定实际通道。`disable` 描述原生关闭，新增可选 `disable_effort=none` 表示已经验证的 effort 编码。Pi 只在后者存在时显示 off。
- [目录聚合](../../backend/internal/catalog/reasoning.go) 从“取第一个来源”改为按协议合并精确档位及关闭方式，声明来源为已授权集合的并集；实际选号仍逐来源复核。聚合不污染原始契约，不引入能力缓存或新锁。
- [Responses 入口](../../backend/internal/server/responses.go) 同步策略补入的默认 effort 到既有解码请求，修复原生 body 已更新、Chat 桥接仍使用旧请求的遗漏。
- [码道执行](../../backend/internal/server/chat.go) 补齐普通单次调用的编码诊断；原生 disabled 也记录实际控制值。摘要继续原有独立策略，未新增重试或更改输出上限。
- Pi 两个生成入口共用 `disable_effort` 语义；原始/共享管理界面及 OpenAPI 类型同步。沿用首批 schema 13，没有再次迁移状态或自动启用策略。

## 真实调用证据

通过既有授权网关 `127.0.0.1:10087` 测试精确原始来源，未修改权限、账号或运行配置。公开 profile 的请求按限流节奏读取；第一次并行查询触发网关 429，后续串行补齐，未把这些限流当成平台不支持。

生成入口共 27 次请求：23 次来源探测，加 4 次隔离候选验收；其中 22 次 HTTP 200 且完整返回正确答案，4 次参数负对照 HTTP 400，1 次 ChatGPT 上游 HTTP 429。这里统计网关请求数，不代表不可观测的上游内部尝试数。实际调用照常消耗额度和计入原服务用量。

| 来源 | 请求对照 | 结果 |
| --- | --- | --- |
| CodeArts deepseek-v4.1-flash | low / medium / high / xhigh / max，各一次 | 全部 200、stop、答案 391 |
| CodeArts deepseek-v4.1-flash | 非法字符串 / 对象类型 | 两次 400；非法字符串响应列出接受的参数集合 |
| CodeArts deepseek-v4.1-flash | effort=none | 200，但仍有 20 reasoning token，因此不发布 effort 关闭能力 |
| CodeArts deepseek-v4.1-flash | Chat thinking.disabled | 200，输出 2 token，无思考 token 明细；与独立原生关闭编码一致 |
| CodeArts deepseek-v4.1-flash | Responses low / Messages disabled | 两次 200，分别 completed / end_turn，答案 391 |
| WorkBuddy deepseek-v4.1-flash | low / medium / high / xhigh / max，各一次 | 全部 200、stop、答案 391 |
| WorkBuddy deepseek-v4.1-flash | 非法字符串 / 对象类型 | 两次 400，业务码分别 11133 / 11101 |
| WorkBuddy deepseek-v4.1-flash | effort=none / Chat thinking.disabled | 两次 200，reasoning token 均为 0 |
| WorkBuddy deepseek-v4.1-flash | Responses low / Messages disabled | 两次 200，分别 completed / end_turn，答案 391 |
| ChatGPT gpt-6.2-sol | 非法 effort 负对照 | 上游 429；不能由此判断档位集合，未发布能力 |

候选服务使用隔离状态、真实适配器及合成平台凭据，编码后的请求经本机测试中继送给既有网关，由原服务负责真实认证。以下四次额外调用检验了候选策略、共享路由和实际 Pi 进程：

| 候选路径 | 出站控制 | 输入 token | 输出 token | reasoning token |
| --- | --- | ---: | ---: | ---: |
| 共享名称 → CodeArts，Responses 缺省 | medium | 43 | 21 | 19 |
| Pi → 共享名称 → CodeArts | xhigh | 465 | 21 | 19 |
| 共享名称 → WorkBuddy，Responses 缺省 | medium | 534 | 4 | 2 |
| Pi → 共享名称 → WorkBuddy，off | none | 509 | 1 | 0 |

这些证据证明链路接受/校验、编码和完整结束，不用于推导档位的质量、时延或成本差异。原服务版本仍未取得，候选构建版本为 `v0.4.24-3-g685dcfc-dirty`；未把候选版本当作生产版本。

## 23 平台逐项状态

“样本 404”仅表示本次查询的精确来源不在当前可解析目录，不等于整个平台不支持或完全没有账号。公共共享名称与底模名称不能证明其平台归属。未取得可验证来源时保持未知，不猜测凭据或绕过分组权限。

| 平台 | 代码路径与本轮证据 | 控制发布 / 继续条件 |
| --- | --- | --- |
| CodeArts | 原生 Chat 请求、独立摘要策略；本轮上述实测 | 已新增 deepseek-v4.1-flash，其他型号仍需验证 |
| WorkBuddy | Chat 保留字段；本轮上述实测 | 已新增 cn/deepseek-v4.1-flash，不扩展 global 或其他型号 |
| Trae | 原生 prepareBody 保留顶层参数；首批 glm-5.3 非法值也被接受 | 新增 TokenPony 样本返回 502。等级控制待证实，需原生有效字段或能区分忽略参数的对照 |
| Qoder | chatBody 放入 parameters；cn/auto、cn/qmodel_latest 原始 profile 403 | 权限受阻；部署管理员提供有权访问的精确来源后验证，不借共享名称绕过 |
| Kiro | chatBody 明确拒绝 thinking / reasoning_effort；us-east-1/auto profile 可见 | 当前适配器不支持；需有证据的原生控制协议才能改造，不注入提示词冒充控制 |
| ChatGPT | Chat→responsewire effort；原生 Responses 保留字段；gpt-6.2-sol profile 可用、实测上游 429 | 配额/上游限流受阻；恢复后验证实际账号支持集合、关闭及两入口 |
| Claude | Chat→messagewire adaptive/effort/预算；原生 Messages 独立 | global/claude-sonnet-4-5 样本 404；需实际目录 ID 与已授权来源 |
| TeleAgent | chat-flash 首批已验证 | 续批新增 chat-pro、chat-flagship、chat-nano，关闭方式见续批结果 |
| MobileClaw | glm-5.3 首批已验证 | 新增 cn/deepseek-v4.1-flash 的 Chat 五档和关闭 |
| OfficeAce | GLM-5.3 / GLM-5-test 前缀主动移除三个思考字段 | 这些路径当前不支持；glm-5.3 样本 404，需原生通道证据后局部修复 |
| DeepSeek | cnapi 按实际协议走 Chat / Messages / Responses 编码 | cn/deepseek-v4-flash 样本 404；需实际来源，不能继承码道或 WorkBuddy 结果 |
| Zhipu | cnapi；普通 cn 与 coding-cn 独立 | cn/glm-5.3 样本 404；需分别验证套餐、模型及实际协议 |
| Kimi | cnapi；普通 cn 与 coding-cn 独立 | cn/kimi-k2.6 样本 404；需实际目录及模型控制语义 |
| MiniMax | cnapi；普通 cn 与 coding-cn 独立 | cn/MiniMax-M3 样本 404；需实际来源；不按 M Plan 名称猜等级 |
| Gemini | API 走 cnapi；CLI 走 googlewire；2.5 系列现有预算映射、其他走 level | api/cli 的 gemini-3.1-pro-preview 样本均 404；需分别验证，现有预算常量不升级为通用契约 |
| Antigravity | Google 转换后改 thinkingBudget；Claude 预算受输出上限约束 | global/gemini-3.1-pro-high 样本 404；需完整通道验证，不继承 Gemini 能力 |
| Grok | Build Responses；Chat 走 responsewire | build/grok-code-fast-1 样本 404；需真实 Build 目录及权限 |
| OpenCode | Zen/Go 与实际协议、模型路由绑定 | zen/glm-5.3 样本 404；需实际目录，不能跨套餐声明 |
| CommandCode | 按原生目标与账号协议规则选择编码 | global/claude-sonnet-4-6 样本 404；需验证目标协议后发布 |
| Cline | 固定 Chat；reasoning 别名归一仅影响输出 | global/anthropic/claude-sonnet-4.6 样本 404；输出思考不证明可调等级 |
| Bedrock | messagewire + Bedrock 消息封装 | us-east-1/anthropic.claude-sonnet-4-6 样本 404；需真实区域/model ID/权限 |
| Vertex | Google 原生编码 | us-central1/gemini-3.1-pro-preview 样本 404；需实际 location 与来源 |
| TypeSafe | System One 专用决策入口，不注册本计划聊天模型 | 本计划不适用，不添加虚假的聊天或等级能力 |

平台负责人/部署管理员负责解除账号目录、权限或配额阻塞；开发后续按该精确来源补充编码断言、参数正负对照、Pi/共享路由后，才在 `VerifiedReasoning` 发布。Kiro、Trae、OfficeAce 的开发前置是取得有效原生控制证据。上述外部条件未满足，R4 不标为全平台完成。

## 检查与可复现入口

- `make check build`：通过，包含前端、API 类型同步、Go vet/全套测试、架构和项目脚本检查。随后明确页面的默认档位预览文案，已重新通过 frontend-check、构建及浏览器检查；关闭控制诊断补充已通过下述针对性竞态检查和最终构建。
- `go test -race ./internal/server ./internal/catalog ./internal/provider ./internal/requestpolicy -run Reasoning -count=1`：通过，覆盖新增来源、共享协议并集、默认值、显式关闭/非法字段、日志与租约释放。首批完整 race 结果保留在首批验收；本轮没有改变锁域或持久化事务。
- 启动器 26 项测试通过；实际 Pi 1.6.1 假上游测试确认 medium、xhigh、off→none。
- R4 候选真实测试：`backend/internal/server/reasoning_r4_live_test.go`，默认跳过；只有显式 `CODEARTS_REASONING_R4_LIVE=1`、loopback relay 和网关密钥才执行，最多四次候选中继请求。常规回归不读取真实凭据或调用上游。
- 浏览器 `reasoning-smoke` 通过：四来源原始策略、原生关闭与 Pi off 的区别、共享档位来源数量与排除预览、保存交互；已检查实际截图。
- `git diff --check` 与修改文档的本地链接检查通过。

原始脱敏日志和截图位于 gitignored 的 `artifacts/reasoning-r4/`；其中 `live.jsonl` 为 23 次来源探测，`candidate-live.log` 为四次候选验证。`profiles.json` 保留精确查询 ID 与结果。源码、页面和能力声明仍需随候选版本部署后才对现用服务生效。

参考资料：[DeepSeek 官方控制语义](https://api-docs.deepseek.com/guides/thinking_mode/)和[OpenAI reasoning 文档](https://developers.openai.com/api/docs/guides/reasoning)。它们用于核对字段含义，本次能力发布由精确代理通道的实测决定；码道 none 的反例说明不能直接照搬底模规格。

最新状态：正常组全部 52 个来源已接入并完成本机部署，见[部署与线上验收](REASONING-CONTROL-DEPLOY-2026-11-27.md)。本文前述“未部署”保留各历史批次当时的事实。
