# Claude Code 内置 WebSearch 适配验收（2026-11-28）

已部署 `v0.4.28-local.20261128161500` 至本机 `/opt/codearts2api`，
`codearts2api.service` 监听 `127.0.0.1:10087`。健康检查正常（9 个账号均 ready）。
受管升级保留旧程序及升级前数据备份，schema 13 未改变。

## 原因与修改

Claude Code 先让模型调用普通 `WebSearch` 工具，再单独发送包含
`web_search_20250305` 的 Messages 请求。原 Chat 转换把后者变为普通函数，
网关没有执行搜索，客户端因此读不到服务端搜索结果。

本次适配 Sub2API 固定版本 `ba81c7fd758e425d67f856d601147ef0c5263d3f`
的搜索结果 envelope 和 SSE 顺序。来源与 LGPL 许可见
[UPSTREAM.md](../../backend/internal/responsescompat/UPSTREAM.md)。

- `/v1/messages` 在模型预算预留之前识别独立 hosted-search 请求。
- 对 Chat-only 平台调用现有默认外部搜索服务；授权、请求预算、并发和记账
  复用 `/v1/search` 的同一入口，每次只预留和记录一次。
- JSON/SSE 返回 `server_tool_use`、`web_search_tool_result` 和带来源的摘要。
- 普通函数工具及已有 NativeStreaming 平台仍走原来的协议路径。
- 真正无结果返回空数组；缺省服务、权限和上游错误返回错误，不伪造成功。

## 验证

- `make check build` 全部通过：前端、Go tests/vet、架构检查、客户端脚本、
  部署/迁移及现有兼容来源检查。日志：`artifacts/websearch-diagnosis/check.log`。
- 专项 `go test -race` 通过，覆盖流式与非流式内容、搜索权限、错误、取消释放、
  单次预算不重复预留、普通同名工具、原生协议保留及 SSE 写失败停止。
- 发布包由 `deploy/package_release.py` 构建，管理升级校验完整性，启动后核对
  实际进程二进制并通过 `/health`。
- 真实 Claude Code 2.1.238，模型 `kimi-k3`，只允许 `WebSearch`，
  `--strict-mcp-config --mcp-config '{"mcpServers":{}}'`，关闭所有 MCP。
  搜索 `Attention Is All You Need arxiv`：模型工具调用、独立搜索和最终回答
  均 HTTP 200。独立搜索响应含三类预期块及 `web_search_requests: 1`；
  最终回答给出 `https://arxiv.org/abs/1706.03762` 和来源链接，进程退出 0。
  脱敏证据：`artifacts/claude-builtin-search/live-result.json`。

此次真实客户端还发送了一条无工具的辅助请求，返回既有 400；它未阻断
主对话或搜索闭环，本记录不将辅助请求计为已兼容。

## 当前范围

内置入口是客户端原来的 WebSearch，执行后端是面板默认外部搜索服务，
不是把任意模型变为 Anthropic 官方搜索。当前兼容一个独立
`web_search_20250305` 工具、文本查询及正整数 `max_uses`，每次搜索一次。
混合工具、其他版本、域名过滤和地理位置选项明确拒绝；不默默丢弃这些约束。
Token 字段为兼容零值，账本保持搜索 token 用量未知，不伪造计费回执。

`--search-provider` 继续只控制可选 MCP 工具的来源，不改变内置入口。
已有原生协议平台未逐个进行真实上游搜索验证；其转发回归测试通过。
用法和配置见[外部搜索](../EXTERNAL-WEB-SEARCH.md#claude-code)。
