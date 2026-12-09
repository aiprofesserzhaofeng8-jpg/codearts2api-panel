# 统一模型的客户端工具路由计划

已实施，2026-12-04 部署到本地 10087。目标是让 Pi 在使用已授权的新型号时，可以通过已实现客户端工具往返的适配器发送请求。范围包括所有发布聊天模型的平台。Kiro 和 Trae 用于首批 Pi 端到端验收。 （2026-12-09 盘点：已实现；Kiro 指定型号真实验收与历史部署有记录；新型号全平台验证待核实；依据见[状态核对表](IMPROVEMENT-BACKLOG-PLAN.md#p12-计划文档状态盘点)。）

## 实际交付

- 流式 Chat Completions、Messages 和 Responses 对普通客户端函数声明及工具结果采用新的筛选条件。19 个具备相应传输能力的平台可尝试工具能力未知的型号。非流式请求、混入托管工具的请求仍要求来源声明支持。目录继续展示型号原有的验证状态。
- Gemini、Vertex AI 和 Antigravity 对未知型号保留显式声明要求，涉及签名的工具历史依赖客户端回传元数据。AWS Quick 使用模式声明，TypeSafe 使用独立决策入口。
- 旧筛选代码在 Kiro 和 Trae 的隔离测试中各返回一次 400，两者均有零次上游推理。新代码下，各自从模拟上游刷新目录并授权统一模型，真实 Pi 执行本机 read，第二轮正确返回随机码。后端全量测试通过。[隔离验收](../../backend/internal/server/new_model_tools_test.go)
- 已部署构建 `v0.5.3-local.20261204160335`。受管安装器完成备份、数据格式 16 到 17 的迁移与健康检查。Pi 在本地 10087 使用公开名称 `qwen3-coder-next` 成功读取临时文件并返回随机码。服务记录的两次请求均为 HTTP 200，实际来源均为 `kiro/us-east-1/qwen3-coder-next`。

## 修复前哪些平台受影响

修复前，统一模型按来源筛选。请求携带工具时，只保留 `ToolCalling == "supported"` 的来源。目录同步可以成功，Pi 也能看到模型，但当分组内的候选全部缺少这项声明时，网关会在发给上游前返回 400。直接指定原始型号走另一条路径，验收要使用客户端看到的统一模型名。[统一路由](../../backend/internal/catalog/unified_routing.go) · [来源证据合并](../../backend/internal/catalog/source_capabilities.go)

注册表有 23 个适配器，另有独立装配的 CodeArts。下表按目录代码分类。判断条件是请求携带客户端函数，分组内没有其他满足要求的来源。[平台注册表](../../backend/internal/app/platforms/adapters.go) · [CodeArts 目录](../../backend/internal/upstream/codearts/catalog.go)

| 来源 | 当前目录如何处理工具能力 | 对统一模型的影响 |
| --- | --- | --- |
| ChatGPT（OpenAI API Key、Codex 登录）、Claude、MobileClaw、Grok、Antigravity、CommandCode、Bedrock、Vertex AI | 其聊天型号记录未填工具支持字段。Vertex 使用管理员配置的型号。 | 包括已有型号在内，缺少来源声明就会被过滤。 |
| DeepSeek、Kimi | 两者使用 cnapi，初始化时没有为型号提供工具能力记录。 | 官方 API 的模型同样可能被本地拦截。 |
| Kiro、Trae、CodeArts、TeleAgent、Qoder | 按精确来源补充工具支持记录。Trae 的目录适配器还对一个精确 ID 直接标注支持。 | 对照表未覆盖的新来源可能被过滤。 |
| 智谱、MiniMax、Gemini | 智谱和 MiniMax 按已有 ID 补充声明。Gemini API 只给部分型号标注支持，CLI 参考目录未填此项。 | 同一平台可出现部分型号可用、部分被拦。Gemini 涉及签名的链路还须验证客户端能回传签名。 |
| WorkBuddy、Cline、OpenCode | 读取上游的可选工具能力字段。 | true 满足工具筛选，false 明确排除，缺省时可能因未知被过滤。 |
| OfficeAce（云果办） | 动态及预置目录均给发布的型号标注支持。 | 可通过这一项检查。 |
| AWS Quick | Fast、Balanced 标注支持，Smart 标注不支持。 | 前两种可通过，Smart 按模式限制排除。 |
| TypeSafe / System One | 只发布决策目录，聊天目录为空。 | 不适用。 |

[版本化来源记录](../../backend/internal/catalog/default_models.json) · [ChatGPT](../../backend/internal/chatgpt/client.go) · [MobileClaw](../../backend/internal/mobileclaw/client.go) · [cnapi](../../backend/internal/cnapi/client.go) · [Gemini](../../backend/internal/gemini/client.go) · [OpenCode](../../backend/internal/opencode/catalog.go) · [OfficeAce](../../backend/internal/officeace/models.go) · [AWS Quick](../../backend/internal/awsquick/client.go)

## 改哪里

Sub2API 的 OpenAI 透传账号可以将型号交给上游判定，同时保留账号类型和显式过滤条件。这段实现解决的是型号准入。我们借鉴这个原则，让具备工具传输能力的适配器接收型号能力未知的请求。[Sub2API 固定版本源码](https://github.com/Wei-Shaw/sub2api/blob/874e1b337a0d3b2c9c476454909cec1df119e8a7/backend/internal/service/account.go#L988-L1017)

1. 遍历项目已注册的推理适配器，按实际入口、流式模式和工具类型核对三个环节：发送函数定义、返回结构化调用、回传执行结果。记录哪些链路可完成往返，哪些只能处理纯文本或上游自带工具。复用既有协议测试和验收记录。[Kiro 验收](../acceptance/KIRO-OPUS-TOOLS-VISION-2026-12-03.md) · [CodeArts 和 Trae 验收](../acceptance/CODEARTS-TRAE-TOOLS-2026-11-19.md)
2. 在统一模型现有候选过滤处使用同一规则。显式支持沿用当前路径。来源或原生型号明确不支持就排除。型号能力未知时，只让已适配当前客户端函数往返的链路进入既有选号流程。这个判断按来源和协议生效，后续同步相同链路上的新型号可直接复用。首轮函数声明和第二轮工具结果使用同一规则。[请求需求解析](../../backend/internal/protocol/requirements.go)
3. 路由和目录展示分别使用各自的证据。允许传输的未知型号在目录中仍显示未知。图片、最大输出、思考控制、分组授权和账号准入继续各自校验。Pi 在本地执行客户端工具。服务端内置搜索使用其现有路径。

## 验收

- **跨平台复现与修复。** 分别向隔离的 Kiro 和 Trae 目录添加一个全新的型号 ID，经过刷新、统一模型映射及分组授权。修复前记录本地 400 和上游零调用。修复后从 Pi 通过统一模型名读取临时文件里的随机码，核对调用事件、参数、结果回传和最终回答。两例均使用未登记的新 ID。
- **全平台路由覆盖。** 以注册清单和独立的 CodeArts 入口为基准，对每个聊天适配器的已适配链路用隔离用例检查预期放行或拦截。用 WorkBuddy 覆盖上游字段缺省和显式 false，用 OpenAI API Key 与 Codex 登录分别覆盖同平台的两种链路。TypeSafe 的聊天目录应为空。
- **筛选准确。** 用混合来源验证每项要求由同一来源满足。覆盖明确不支持（含 AWS Quick Smart）、适配器不能传工具、无分组权限、同时请求未支持的图片、超出已知输出上限，并核对不合格来源收到零次请求。复核已登记的 Kiro Opus 4.5、普通文本以及 Messages、Responses 和非流式入口的既有行为。
- **真实上游。** 在已授权的真实测试范围内选择一个 Kiro 非 4.5 型号，通过公开模型名完成同一只读往返。记录地区、实际型号与结果。遇到上游拒绝，要让客户端收到真实原因，已交付的工具调用禁止重放。其他适配器分别记录隔离验收与已有真实验证结果。
