# 在 Ubuntu 面板使用 AWS Quick

打开「账号池 → 添加账号 → 更多平台 → AWS Quick」，选择浏览器授权。在运行面板的电脑打开授权链接并登录 AWS Quick。看到授权完成提示后，返回面板点击「检查授权」，核对身份并确认保存。浏览器通过本机回环端口将授权结果交给面板，当前流程适用于面板与浏览器在同一台机器上的部署。

保存后刷新模型目录，将该账号加入调用方密钥所在的分组，并授权需要的原始型号或相应统一模型。用该分组密钥向 `/v1/chat/completions` 提交对话消息。设置 `stream: true` 获取流式回复。多轮对话须在 `messages` 中带上历史，面板为每个请求创建独立的 Quick 对话。

通过请求的 `model` 字段选择对话模式：

- Fast 使用 `awsquick/global/fast`
- Balanced 使用 `awsquick/global/balanced`
- Smart 使用 `awsquick/global/smart`

三个模式均使用生产环境的 Social 登录。模型目录显示配置的模式，账号实际可用性以调用结果为准。

### 调整思考强度

在模型的客户端策略中把「思考控制」设为「已验证控制」。使用统一模型时，在「公共客户端策略」选「已验证控制」和默认档位，保持「自定义上下文与输出」关闭即可沿用来源限额。保存后在 Pi 打开 `/model` 刷新目录，即可为 Fast、Balanced 或 Smart 选择 `low`、`medium` 或 `high`。

通过 `/v1/chat/completions` 调用时填写 `reasoning_effort`。例如选择 `model: "awsquick/global/balanced"` 和 `reasoning_effort: "high"`，网关会向 AWS 发送 `agent_mode: "balanced"` 和 `thinking_effort: "high"`。省略档位时采用管理员配置的默认值。管理员也留空时，请求使用 AWS 默认行为。

2026-12-02 在隔离测试账号上逐一发送三个模式与三个档位的九种组合，全部收到了完整回答和实际模型回执。另用 `thinking_effort: "off"` 测试三个模式，请求都完成了，但 AWS 回执没有返回生效档位，目前无法确认关闭效果。

### 查看这次命中的模型

在 `/v1/chat/completions` 的 JSON 响应中读取顶层字段 `resolved_model_id`。使用 SSE 时，在带有 `finish_reason` 的结束分片读取同一字段。它来自 AWS 本轮用量回执。AWS 未提供型号时，响应省略该字段。

`model` 仍表示请求选择的模式或公开模型名。例如，一次 Smart 请求的 `resolved_model_id` 是 `us.anthropic.claude-sonnet-5`。底层型号由 AWS 按请求分配。

### 在 Pi 中使用工具或图片

需要调用 Pi 的工具时使用 Balanced，无需配置 MCP。

```sh
pi --provider codearts-local --model awsquick-balanced
```

在 Smart 中聊天或看图时，使用 `pi --provider codearts-local --model awsquick-smart --no-tools`。升级服务后先在面板刷新模型目录，再重新打开 Pi 的 `/model`。三个模式都在真实 Quick 账号上读出了 PNG 中的随机字符。

通过 API 发图时，在 `messages[].content` 使用 `type: "image_url"`，将图片放在 `image_url.url` 的 Base64 data URL 中。每张最多 10 MiB，单次请求（含历史）最多 20 张，同时受网关请求体上限约束。适配器上传图片，等待租户附件扫描放行，将文件引用放入本轮对话。扫描拒绝时本轮请求返回错误。

客户端通过 `tools` 声明函数。Quick 根据函数定义生成调用请求，适配器校验函数名并返回 OpenAI 格式的 `tool_calls`。客户端执行函数后，用同一个 `tool_call_id` 把结果加入下一轮的 `messages`。这种工具桥接依赖模型遵守调用格式，启用工具时需等模型输出完整后才能交付。搜索和额度查询尚未接入。

Ubuntu 上的独立服务验证使用 [aws-quickwork-2api v0.5.0](https://github.com/jasonxu114514/aws-quickwork-2api/tree/10753f706da9829de7b9c97d6a04c243f7b3da4e)。面板通过自己的 Go 适配器连接 AWS，复用面板现有的分组、账号租约和计量。

### 通过 MCP 验证 Smart 的连接器调用

在客户端机器运行只读测试工具。它给每次验证的随机挑战生成回执，监听 `127.0.0.1:18873/mcp`。

```sh
uv run scripts/quick-mcp-probe.py --verify-panel http://127.0.0.1:10087
```

1. 将调用密钥授权给原始型号 `awsquick/global/smart`。在终端的隐藏输入提示中输入该密钥。
2. 给测试工具配置 Quick 能访问的 HTTPS 地址，转发到本机 18873 端口，并将发往本机的 HTTP Host 设置为 `127.0.0.1:18873`。测试工具仅提供 `quick_receipt`。
3. 在 Quick 的 Integrations 中创建 Model Context Protocol (MCP) 连接器，填写 HTTPS 地址（路径为 `/mcp`）。这个随机回执探针可以选择无身份验证，连接后启用 `quick_receipt`。具体步骤见 [AWS Quick MCP 接入文档](https://docs.aws.amazon.com/quick/latest/userguide/mcp-integration.html)。
4. 回到终端按回车。验证程序向面板的 Smart 型号发送挑战，并核对回复中的回执。出现 `PASS` 表示工具调用及回传成功。若只看到工具调用日志，则还需要检查模型回复。结束时按 Ctrl+C 停止服务并关闭临时转发。
