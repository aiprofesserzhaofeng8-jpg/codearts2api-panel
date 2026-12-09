# Kiro 协议来源与维护

独立 Go 适配器按项目现有 provider 接口编写，没有复制其他项目的账号池、持久化、重试、代理执行或计费模块。它调用 Kiro 原生端点，不调用 CLI/ACP，不执行工具，也不扫描用户主目录。

协议事实主要参考 MIT 项目 [xwteam/kiro2api](https://github.com/xwteam/kiro2api/tree/4e82d5819e395f2a9f39b62c04fc01f62a83e75d)，固定提交 `4e82d5819e395f2a9f39b62c04fc01f62a83e75d`：

- `src/kiro/endpoint.rs`、`credential.rs`、`refresh.rs`：地区、OAuth 刷新和 API Key 认证。
- `src/kiro/login/builderid.rs`：Builder ID OIDC 设备授权。
- `src/models_cache/client.rs`、`model.rs`：动态模型目录和上下文元数据。
- `src/kiro/wire.rs`、`convert.rs`、`eventstream/`：会话、工具和二进制事件流的字段形状。

API Key 的 Q 服务根路径与两个不同操作 target 另核对 MIT 项目 [satiyap/pi-kiro-api](https://github.com/satiyap/pi-kiro-api/tree/86c8f2da604fb6b0ee141b52ccc1fc540d4bb430) 的 `src/kiro/discover.ts` 与 `stream.ts`，固定提交 `86c8f2da604fb6b0ee141b52ccc1fc540d4bb430`。两类凭据不混用元数据端点。

参考项目的 MIT 许可保留在 [licenses/THIRD-PARTY-MIT.txt](../../../licenses/THIRD-PARTY-MIT.txt)，随 Linux / Windows 附件和镜像分发。此处的协议转换代码由本项目实现；没有采用参考项目的指纹伪装、模型猜测、字符估算计费或跨端点推理重试。

标准认证契约另核对 AWS 官方的 [RegisterClient](https://docs.aws.amazon.com/singlesignon/latest/OIDCAPIReference/API_RegisterClient.html)、[StartDeviceAuthorization](https://docs.aws.amazon.com/singlesignon/latest/OIDCAPIReference/API_StartDeviceAuthorization.html) 与 [CreateToken](https://docs.aws.amazon.com/singlesignon/latest/OIDCAPIReference/API_CreateToken.html)。登录选项见 [Kiro 认证说明](https://kiro.dev/docs/getting-started/authentication/) 与 [CLI 命令说明](https://kiro.dev/docs/cli/reference/cli-commands/)。

## 实现约束

- 数据面固定在账号地区的 `q.<region>.amazonaws.com`。OAuth 使用 `/generateAssistantResponse`；API Key 使用根路径和 `AmazonCodeWhispererStreamingService.GenerateAssistantResponse`，附带 `TokenType: API_KEY`。不在失败后探测其他数据端点或重复生成。
- 目录使用 `AmazonCodeWhispererService.ListAvailableModels`；API Key 使用同地区 Q 根路径，OAuth 美国使用 CodeWhisperer 元数据域名、欧洲使用同地区 Q 域名。目录分页有界；不添加静态猜测型号、窗口或价格。
- Kiro CLI 的 `runtime/management.<region>.kiro.dev` 是另一协议入口；本实现选择上述 AI_EDITOR 协议，没有把不同入口和认证方式当作可以任意替换的镜像。
- `region` 是数据地区，`auth_region` 是 OIDC / social 发令牌地区；显式导入时保持两者独立。profile ARN 的地区必须与显式数据地区一致。
- OIDC 设备授权按上游轮询间隔执行，`slow_down` 加长间隔；10 分钟内存会话、128 项上限、取消即失效。链接严格限制官方 HTTPS 域名。
- 刷新响应处理后立即返回凭据，由已有账号协调器完成条件提交，不在轮转和提交之间追加目录/资料请求。
- CRC 校验完整 AWS 帧，损坏即失败，不尝试跳过坏字节后宣布成功。单帧 8 MiB，工具参数累计 8 MiB；工具 JSON 和大整数保留原始表示。正常帧边界的 HTTP EOF 是该协议的结束方式，无法识别上游在完整帧之后错误地正常关闭连接的情况。
- 空文本事件不提前提交角色或成功状态；推理事件中出现错误类型或 null 内容时失败，不跳过损坏内容后完成。空响应、半帧与未完成工具仍不能作为成功结束；本地故障注入不等于真实 Kiro 故障已恢复。
- 仅转发上游明确返回的 token 计量；credits 不冒充 token 或美元费用。未知计量继续沿用网关原有未知用量规则。
- 上游没有 token 回执时，Chat 流末尾按 `contextUsagePercentage × 目录 maxInputTokens` 给出带 `"estimated": true` 的 `prompt_tokens`（`completion_tokens` 为 0），供客户端显示上下文与触发压缩。网关计量忽略该估算，请求仍记为未知用量；目录没有窗口时不生成。精确回执始终优先。

## 更新与验收

协议可能随 Kiro 客户端更新。变更前核对实际端点与脱敏捕获，再更新本目录的模拟上游测试；不得把真实凭据或请求内容加入夹具。真实账号登录、模型生成、API Key 路由和到期续期尚未验收，不能据模拟测试宣称上游长期可用。

## 2026-11-08 响应格式兼容

行为参考 MIT 项目 [kiro-cpa-plugin 的成功响应处理](https://github.com/nguyenha935/kiro-cpa-plugin/blob/1f498ab543bc909f2661a1b41ee26d1b48672ba4/internal/runtime/executor/kiro_executor.go)：成功响应直接交给事件流解析器，不能仅凭 Content-Type 拒绝。本次按现有适配器独立实现，没有引入该项目的执行器、重试或账号池代码。

本项目以有界缓冲查看响应体首字节，合法帧继续逐帧处理；JSON 错误最多读取 64 KiB 加一个超限检测字节。只映射已知机器错误码，未知代码和原始错误正文不对外暴露。JSON 错误不是生成结果，HTTP 200 也不能覆盖帧中的异常。所有 CRC、帧长度和未完成工具校验仍然生效；不增加持久化、后台任务、模型替换或端点重试。

验收边界与真实账号验证命令见 [Kiro 响应修复验收](../../../docs/acceptance/KIRO-RESPONSE-FIX-2026-11-08.md)。

## IdC 应用令牌选择修复

2026-11-08 检查发现 applyToken 在 IdC 响应同时含 accessToken/idToken 时错误优先保存 idToken；登录和续期共用此函数。现统一只接受 accessToken，缺少它时失败，保留已有刷新令牌的规则不变。依据 [AWS CreateToken 的 accessToken 定义](https://docs.aws.amazon.com/singlesignon/latest/OIDCAPIReference/API_CreateToken.html)，应用 Bearer 应使用 accessToken。旧测试中优先 idToken 的预期已纠正，并补充仅返回 idToken 时拒绝的测试。

这是可确定的源码缺陷，但尚未证实用户当前状态保存的就是 idToken。先前只读工具不刷新凭据，因此 token 过期也可能导致真实 403。修复不会把已保存的身份令牌自动变为访问令牌；实际恢复需要在修复版中通过正常续期/登录事务更新凭据，不能绕过存储提交直接轮转 refresh token。

## 思考档位声明与转发（declared，未实测）

`additionalModelRequestFields` 的字段位置与结构属于逆向协议及公开参考，并非官方 OpenAI/Anthropic 公开契约；核对来源：

- Apache-2.0 项目 [d-kuro/kirocc](https://github.com/d-kuro/kirocc/tree/7a2ba670286ca16ae89fe792ea935b3751179421) 的 `internal/kiroproto/types.go`、`internal/reqconv/build_payload.go`、`internal/kirocatalog/client.go`（`ListAvailableModels` 返回的 `additionalModelRequestFieldsSchema`）。
- [cheaper-inference/OmniRoute](https://github.com/cheaper-inference/OmniRoute) 的 `open-sse/translator/request/openai-to-kiro.ts`、`open-sse/executors/kiro.ts`（PR #6213、#6726/#6576、#9163、#14284、#16098）。
- Kiro 官方说明 [Reasoning effort](https://kiro.dev/docs/models/effort/)。

本项目独立实现并遵守以下边界：

- 目录解析仅读取上游 `ListAvailableModels` 中的 `additionalModelRequestFieldsSchema.properties.output_config.properties.effort.enum` 或 `additionalModelRequestFieldsSchema.properties.reasoning.properties.effort.enum`（两者互斥），写入 `Evidence.Kind="upstream_declared"`；不采用 `kirocc`/`OmniRoute` 的按模型名硬编码档位表，也不注入 `<thinking_mode>` 提示词或伪造 `max_tokens`。
- 目录导出状态保持 `declared`，不添加 `VerifiedReasoning`。仅当目录或管理员策略声明了档位且请求的 `reasoning_effort` 位于该列表内时才在请求体根部写入 `additionalModelRequestFields`；未传档位时不发送该字段；未声明或越界直接返回 400、不静默降级。
- 仅依据精确常量元数据区分 `output_config.effort` 与 `reasoning.effort`；若仅存在管理员声明而无上游 schema 元数据，默认仅发 `output_config.effort`，不按模型名猜测。
- 因 Claude 部分型号不支持 `thinking.type=disabled` 且 `AI_EDITOR` 端点尚未实测，继续拒绝 `thinking` 参数。
- 上游返回 400（如 `Effort configuration is currently not available`）仅终止本次请求，不换号重试、不让模型进入冷却、不记账号故障。
- 尚未经真实 Kiro 上游验证的范围：`AI_EDITOR` 的 `ListAvailableModels` 端点是否实际下发 `additionalModelRequestFieldsSchema`；真实 `q.<region>.amazonaws.com` 端点是否接受仅含 `output_config.effort` 的 `additionalModelRequestFields`（是否需要附带 `thinking.type=adaptive`）；各档位（如 `low` 与 `max`）在真实上游上的 `reasoningContentEvent` 差异。
