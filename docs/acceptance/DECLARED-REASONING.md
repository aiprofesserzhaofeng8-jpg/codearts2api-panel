# 声明档位的导出与传输

注册表有 23 个适配器，另有原生 CodeArts。下表中的 Chat 和 Messages 是客户端入口。Messages 原生路径使用 thinking / output_config.effort。经过通用 Messages→Chat 转换时，legacy 入口对 effort 和预算有限制，不能把 Chat 的声明直接发布给 Messages。

| 平台 | Chat 的 effort / thinking | Messages 入口 | 本批按声明导出 Pi |
|---|---|---|---|
| WorkBuddy | 修改 model、stream 等字段，其余 JSON 保留 | 通用转换 | 是 |
| Trae | prepareBody 保留两字段，假原生 HTTP 端点收到原值 | 通用转换 | 是 |
| Qoder | 两字段进入 chat parameters | 通用转换 | 是 |
| Kiro | 对显式控制有专用检查 | 经适配器约束 | 否 |
| ChatGPT | Responses 编码把 effort 放入 reasoning，thinking 有限制 | 转换后进入 Responses | 否 |
| Claude | Messages 编码映射有限 effort，验证 thinking | 原生 Messages 可保留原生控制 | 否 |
| TeleAgent | Chat 请求保留两字段 | 通用转换 | 是 |
| MobileClaw | Chat 请求保留两字段 | 通用转换 | 是 |
| OfficeAce | 特定 GLM 路径删除两字段，其余 Chat 路径保留 | 通用转换 | 本批保守排除 |
| DeepSeek | cnapi 依账号协议走 Chat 原样、Responses 或 Messages 编码 | 可走原生，也可转换 | 否 |
| Zhipu | cnapi 依账号走 Chat 或 Messages | 可原生或转换 | 否 |
| Kimi | cnapi 按账号及套餐决定目标协议 | 可原生或转换 | 否 |
| MiniMax | cnapi 按账号及套餐决定目标协议 | 可原生或转换 | 否 |
| Gemini | Google 路径编码 thinkingLevel 或预算 | 转换后走 Google 协议 | 否 |
| Antigravity | 通过既有规则转换为预算，目录 supportsThinking 只作布尔声明 | 转换后走原生协议 | 否 |
| Grok | Responses 编码转换 effort，thinking 受限 | 转换路径 | 否 |
| OpenCode | 账号和模型协商 Chat、Responses 或 Messages | 可原生或转换 | 否 |
| CommandCode | 根据协商结果调用三种编码器 | 可原生或转换 | 否 |
| Cline | chatwire 保留 Chat 扩展字段 | 通用转换 | 是 |
| TypeSafe | 决策接口 | 无通用聊天控制 | 否 |
| AWS Quick | 仅 low、medium、high 编码到 thinking_effort | 走 Quick 编码 | 仅已有验证 |
| Bedrock | messagewire 编码为 Anthropic 请求 | 按 Bedrock Messages 编码 | 否 |
| Vertex | googlewire 转换为等级或预算 | 转换后走 Google 协议 | 否 |
| CodeArts（原生） | 原生 Chat 请求传递扩展字段 | 通用转换 | 是 |

核查入口见[平台注册表](../../backend/internal/app/platforms/adapters.go)、[Trae](../../backend/internal/trae/chat.go)、[通用 Messages 转换](../../backend/internal/protocol/anthropic_thinking.go)、[Chat 编码](../../backend/internal/chatwire/chat.go)、[Messages 编码](../../backend/internal/messagewire/messages.go)和[Responses 编码](../../backend/internal/responsewire/responses.go)。

## 资格与验证

2026-12-06 的离线快照含 18 个提供方、551 个模型条目。按目录顺序，MiniMax-M4 精确命中 opencode-go 的 low、medium、high、xhigh、max。一次同步仅作用于当前已发现、已授权的来源。管理 API 声明 low、medium、high 可覆盖该集合。具体证据见[快照](../../backend/internal/catalog/modelmeta/data/snapshot.json)和[管理 API 回归](../../backend/internal/server/declared_reasoning_test.go)。

使用隔离的 Pi 进程分别选择 low、medium、high，本地假 Chat 端点收到相同的 reasoning_effort。浏览器用例验证了声明标签、档位和 validated 控件。Trae 原生端点测试同时捕获 thinking 与 effort。schema 17 旧读者回归覆盖精确来源、完整统一策略、已有 validated 简写和非法 legacy 简写。真实 Trae M4 的档位执行、质量、时延与用量差异仍待真实账号验证。

## 提交文件

- `api/admin.openapi.yaml`
- `backend/internal/antigravity/catalog.go`
- `backend/internal/catalog/client_references.go`
- `backend/internal/catalog/declared_reasoning.go`
- `backend/internal/catalog/declared_reasoning_test.go`
- `backend/internal/catalog/modelmeta/UPSTREAM.md`
- `backend/internal/catalog/modelmeta/data/README.md`
- `backend/internal/catalog/modelmeta/data/models.dev.json`
- `backend/internal/catalog/modelmeta/data/snapshot.json`
- `backend/internal/catalog/modelmeta/snapshot.go`
- `backend/internal/catalog/reasoning.go`
- `backend/internal/catalog/routing.go`
- `backend/internal/catalog/runtime.go`
- `backend/internal/catalog/unified_projection.go`
- `backend/internal/catalog/unified_routing.go`
- `backend/internal/config/declared_reasoning.go`
- `backend/internal/config/model_policy.go`
- `backend/internal/provider/provider.go`
- `backend/internal/provider/reasoning.go`
- `backend/internal/server/client_profile.go`
- `backend/internal/server/declared_reasoning_test.go`
- `backend/internal/server/models.go`
- `backend/internal/server/provider_login_service_test.go`
- `backend/internal/server/reasoning.go`
- `backend/internal/server/unified_models.go`
- `backend/internal/trae/client_test.go`
- `docs/CLIENTS.md`
- `docs/acceptance/DECLARED-REASONING.md`
- `docs/adr/0019-declared-reasoning-capability.md`
- `docs/architecture/REASONING-CONTROL-PLAN.md`
- `frontend/src/api/generated/admin.ts`
- `frontend/src/features/models/policies.js`
- `frontend/src/i18n/locales/en.json`
- `scripts/check-declared-schema17.py`
- `scripts/connect-client.py`
- `scripts/pi/codearts-models.test.mjs`
- `scripts/pi/codearts-models.ts`
- `scripts/pi/test_reasoning_client.py`
- `scripts/reasoning-smoke.cjs`
- `scripts/test_connect_client.py`
- `scripts/update-model-reference.py`

## 2026-12-06 快照复核

重新拉取的 API 数据与提交 `0c0a845` 的来源版本相同，刷新后新增 0 个模型。两份官方目录 `minimax`、`minimax-cn` 的 `MiniMax-M4` 都明确列出 low、medium、high、xhigh、max。空管理员策略下，Trae 精确来源从离线快照获得五档和 public_registry 证据。关闭能力为 unsupported，Pi 的 off 映射为 null。

[全部 129 个可获得快照档位的型号](DECLARED-REASONING-SNAPSHOT.csv)以忽略大小写后的上游 ID 去重，包含审核别名。清单使用本版目录投影在七个可转发平台的代表范围运行，列出命中的平台、档位和参考 ID。平台目录实际同步到相应型号、使用者有访问权限时才会显示。已有 verified 证据的精确来源优先采用该证据。
