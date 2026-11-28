# Claude Code 搜索、图片与思考档位

## 实现

- 52 个正常来源增加 Messages effort 转换；档位保持原五档或三档，不增加来源、分组授权或默认 effort。
- `output_config.effort` 经过既有策略与原子准入后编码为 `reasoning_effort`。带明确 effort 的 adaptive 外壳可转换；固定 budget、无 effort 的 adaptive、冲突参数仍拒绝。原生 Claude 签名历史继续要求原生来源。
- 启动器从 profile 声明 effort、xhigh_effort、max_effort 能力，保留用户选择；未启用模型沿用保守配置。Claude Code 2.1.238 实际进程验证五档均原样发送。
- 自动注册 `codearts-search` stdio MCP，默认调用 `/v1/search`；可用 `--search-provider` 显式选择 WorkBuddy、TeleAgent、MobileClaw 原生搜索。复用调用密钥与网关权限，错误不换服务重试。适配器内嵌于启动器，单文件分发方式不变。
- 图片复用 Messages 图片块转换、模型图片能力与授权来源筛选，不增加图片生成能力。

## 使用

```bash
python3 scripts/connect-client.py claude --model kimi-k3 -- --effort high
```

在客户端粘贴图片或让它读取图片路径；输入“用 web_search 搜索……并给出来源”。首次工具调用按 Claude Code 正常权限流程批准。三档来源使用 low、high、max；五档来源还支持 medium、xhigh。

## 验证

环境：Linux amd64，Claude Code 2.1.238，Go 1.27.3。

- `make check build`：通过，候选版本 `v0.4.26-local.20261127220000`。
- `go test -race ./internal/provider ./internal/server -run Reasoning -count=1`：通过。
- 27 项启动器测试、4 项 MCP 协议/请求/错误测试：通过。
- `CODEARTS_TEST_CLAUDE=1 python3 scripts/test_claude_client.py`：通过。真实 Claude Code 进程、隔离假网关，五档分别验证图片输入、MCP 发现、搜索调用与结果回传。标题生成等辅助请求与主请求分开检查。
- 服务端原始/共享 Trae 来源、默认/显式档位、流式/非流式和非法控制测试：通过。
- 部署前真实网关 `/v1/search` 和 WorkBuddy 原生搜索返回 200 且包含 arXiv 来源。TeleAgent、MobileClaw 返回已关闭的 403，保持其现有配置。

真实 Claude Code 2.1.238 + 当前生产网关（旧版 v0.4.25）已完成图片和搜索联合验收：共享 kimi-k3 正确识别测试图 `K7P4`，调用 `mcp__codearts-search__web_search` 并返回 `https://arxiv.org/abs/1706.03762`，退出码 0。旧版 profile 会省略 effort；此结果仅覆盖图片与搜索。

## 部署与生产验收

已部署 `v0.4.26-local.20261127220000`。本机 `codearts2api.service` 于 2026-11-27 22:08:33（Asia/Shanghai）启动，PID 1389491；工作目录 `/opt/codearts2api`，状态文件 `/opt/codearts2api/data/state.json`，监听 `127.0.0.1:10087`。受管升级已确认实际运行的新二进制，保留旧程序与升级前备份。

部署后 `artifacts/claude-support/live.py` 完整通过：

- 52/52 来源的 Claude Code effort 声明与已接受档位一致。
- 五个平台 Messages 真实调用均返回 HTTP 200 和正确答案 391：CodeArts kimi-k3/max、WorkBuddy glm-5.4/xhigh、TeleAgent chat-lite/medium、MobileClaw glm-5.3-flash/low、Trae kimi-k2.6/high。
- 真实 Claude Code 2.1.238 使用共享 kimi-k3、high 档位，正确识别图片字符 `K7P4`，调用网关搜索工具并返回论文链接 `https://arxiv.org/abs/1706.03762`，退出码 0。
- 健康检查正常：9 个账号全部就绪、132 个目录模型。

本次修改应用源码及本地客户端启动器，受管升级替换服务二进制；未调整搜索开关或分组权限。使用新启动器开启新会话即可使用新增能力，已有 Claude Code 会话需重新启动。完整脱敏结果在本机 `artifacts/claude-support/live-result.json`。

## 普通会话 400 修复

已部署 v0.4.27-local.20261127233000。Messages 转 Chat 时按原位置接收客户端追加的文本 system 消息，逐块校验内容。原生 Messages 转发继续使用原始信封。协议测试覆盖顶层与内联 system 同时出现、多轮顺序、文本块、图片及工具块拒绝。协议、提示词策略及服务端相关回归通过。

生产环境使用 Claude Code 2.1.238 的打印模式验收，保留默认系统提示和内置工具，使用共享 kimi-k3 与 high 档位。首次发送 hi 收到正常问候，恢复同一会话后读出测试文件中的 BLUE-9317。另一会话正确识别图片 K7P4，调用网关 MCP 搜索并返回论文链接 https://arxiv.org/abs/1706.03762。
