# Kiro 响应与多轮工具回传验收

2026-12-05，Go 1.27.3，本地工作树，隔离状态与 HTTP 假上游。覆盖旧 Q 端点的 AI_EDITOR 适配器及网关。线上事件帧和本次修复的真实 Pi 复测仍待取得。

## 已验证的行为

| 场景 | 结果 |
|---|---|
| 明文推理、代码及辅助事件 | 单独的 reasoningText 或 codeEvent 可以输出。别名只取一次，代码与正文保持顺序。推荐追问、签名、计量和引用不充当正文。 |
| 显式终止 | MAX_TOKENS 经 Chat 返回 length。拒答经 Chat 返回 content_filter，Messages 返回 refusal，Responses 返回 incomplete。普通旧流仍在有效帧后的 EOF 结束。 |
| 状态错误 | invalidStateEvent 在正文后到达时产生流错误。已交付正文只出现一次。明确的请求状态原因返回 400，下一次正常请求可立即使用同账号。未知原因保留上游错误分类。 |
| 四轮工具回传 | 从流式 Chat 入口发送三轮工具调用，第三轮并行，模拟上游交错输出参数。第四次请求逐一核对历史 ID、参数及结果，最终回答带回两个不同标记。覆盖对象参数中的整数 9007199254740993、工具 ID 别名及单一活动调用的无 ID 续片。 |
| 空回复后继续使用同一来源 | 只收到空助手帧或已识别的普通元数据就结束时，保留来源的可调度状态。有剩余尝试次数且没有已报的正 token 用量时，网关最多补试一次。持续为空才报本轮失败，下一轮仍可使用同一来源。 |
| 损坏流的冷却 | 单一统一来源返回格式损坏的推理事件时，首次请求收到 502，冷却期间下一请求收到 503 及 1–5 秒 Retry-After。 |
| 用量 | 嵌套和独立回执各出现一次时，客户端只收到一份用量，网关记录输入 10、输出 2、缓存读取 3，其中输入含缓存写入 1。明确的零计数保留，只有 credits 或缺失输出计数时用量为未知。 |

故障时通过网关请求 ID 关联日志中的实际型号、白名单事件计数、结束原因和交付状态。12 月 5 日的历史记录缺少原生帧，以上用例覆盖可复现的故障机制，现场首次 502 的具体事件仍未知。

主要测试入口为 [Kiro 事件变体](../../backend/internal/kiro/event_variants_test.go)、[空回复恢复](../../backend/internal/server/stream_semantics_test.go)、[网关响应与计量](../../backend/internal/server/kiro_response_test.go)、[工具回传](../../backend/internal/server/kiro_continuation_test.go) 和[统一来源冷却](../../backend/internal/storage/unified_admission_test.go)。

## 推理等级的验证条件

Claude Opus 5.5 的候选字段是请求根级的 additionalModelRequestFields.output_config.effort。[AIClient2API 的实现](https://github.com/justlovemaki/AIClient2API/blob/7c95fba018947fea9d916578c6468c4320d1884e/src/providers/claude/kiro-effort.js)对该型号列出五档。本项目使用的地区、上游端点和型号尚待联合验证。此前 [11 月 27 日的请求记录](REASONING-LEVELS-ALL-2026-11-27.csv) 显示本地适配器拒绝显式 effort，无法据此判断上游执行哪一档。

建议用隔离候选实例、单个已授权来源 kiro/us-east-1/claude-opus-5.5、合成文本进行验证。工具链路最多四次上游调用。等级探针最多八次，分别覆盖省略字段、显式关闭、五个候选档位和一个非法值。先检查上游目录是否返回枚举或参数 schema，已有充分证据的项目可省去生成调用。若非法值和合法值都被静默接受且没有生效回执，继续将相应等级标为待验证。发布的目录需与验证过的取值一致。
