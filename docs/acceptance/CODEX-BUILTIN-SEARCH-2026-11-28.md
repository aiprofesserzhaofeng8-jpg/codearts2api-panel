# Codex 内置搜索适配验收（2026-11-28）

已部署 `v0.4.29-local.20261128170000` 至 `/opt/codearts2api`，
`codearts2api.service` / `127.0.0.1:10087` 健康。schema 13 不变。
实现计划见 [CODEX-SEARCH-PLAN](../architecture/CODEX-SEARCH-PLAN.md)。

## 客户端实际协议

Codex 0.172.0 仅设置 `web_search="live"` 会发送 Responses hosted-search
工具；同时启用 `features.standalone_web_search=true` 和
`model_providers.codearts_gateway.supports_standalone_web_search=true` 后，
原生工具为 `web.run`，由客户端发送 `/v1/alpha/search` 并回填工具结果。

启动器根据新 profile 的 `codex.standalone_web_search` 设置这三项。
旧 profile 保持 disabled，不给旧服务器发送新接口请求。没有安装搜索 MCP。

## 服务端实现

- `/v1/alpha/search`、`/alpha/search`、`/backend-api/codex/alpha/search`
  使用现有鉴权、限流及模型权限解析。
- 普通模型调用默认外部搜索服务，复用 `BeginExternalSearch` 及唯一用量账本。
  1–4 条查询共用一次请求/并发预留和 20 秒期限，按顺序执行，无额外重试。
  客户端请求记一次，服务商可能按每条查询收费；失败停止后续查询。
- 返回 `output`、`results`，每条结果有 `text_result`、唯一 ref_id、URL、标题；
  摘要放在 output。保持真实空结果与错误的区别。
- ChatGPT 原生独立搜索使用原账号准入、凭据与重试职责，保留不透明结果、
  加密字段和大整数，移除 Responses-only 请求字段/头。
  401/403/404/405 不污染模型账号健康。原生搜索无 token/费用回执，沿用
  仅请求次数预算的限制。既有 Responses hosted-search 不受修改。
- Sub2API 引用版本 `ba81c7fd758e425d67f856d601147ef0c5263d3f`；
  [来源与 LGPL 说明](../../backend/internal/responsescompat/UPSTREAM.md)。

## 验证结果

1. `make check build` 通过：Go tests/vet、前端、架构、部署/迁移和兼容来源检查。
   日志 `artifacts/codex-search/check.log`。
2. 专项 race 覆盖三条路由、批次单次预算预留、权限、缺默认配置、失败/取消、
   原生请求保留及工具端点错误不污染账号；新增的原生身份头与预算用例通过。
3. `CODEARTS_TEST_CODEX=1 python3 scripts/test_codex_client.py`：安装的真实
   Codex 连接假网关，内置搜索 → alpha → 下一轮工具结果 → 最终回答，通过。
   `python3 -m unittest discover -s scripts -p test_connect_client.py` 通过。
4. 部署后真实 Codex 0.172.0，模型 `kimi-k3`，临时工作目录、read-only、
   `--ignore-user-config`、空 MCP 配置。搜索 Attention Is All You Need arxiv：
   两次 `/v1/responses` 与一次 `/v1/alpha/search` 均 200；返回 5 条结果；
   客户端事件为内置 `web_search`，最终输出 `https://arxiv.org/abs/1706.03762`。
   进程退出 0。证据 `artifacts/codex-search/live-result.json` 与 `live.log`。

## 条件、失败与当前边界

真实 Kimi 验收显式使用 `model_auto_compact_token_limit=45000`。其既有 profile
当前 context_window=1048576、max_output_tokens=1043456、trigger_tokens=1024，
直接套用会过早进入摘要。初次两轮测试分别发生 2 次与 3 次独立搜索后才结束；
抓包显示搜索后 tools 为空的摘要请求，随后普通请求失去原工具往返上下文。
覆盖阈值后只搜索一次。原策略未修改，首次失败证据保留在
`artifacts/codex-search/first-live-result.json` 和 `compaction-live-result.json`。

搜索协议验收使用启动器 `build_launch` 生成的参数，未经过主入口的 shell
沙箱预检。单独检查 `check_codex_sandbox()` 仍失败：
`bwrap: loopback: Failed RTM_NEWADDR: Operation not permitted`。
因此本机完整启动器/命令执行仍受系统沙箱权限阻塞；未放宽权限或关闭预检。
管理员可按已有 `scripts/install-codex-sandbox.py` 的检查/恢复流程处理后复测。
搜索工具本身无需执行 shell，此次真实搜索闭环已经通过。

普通外部服务支持文本 search_query；域名/时间/地域筛选、cached-only、
open/click/find、图片与专用行情天气等操作明确报错。未实现全套浏览器工具。
ChatGPT 原生 alpha 的真实上游权限及 PAT→Responses 回退未验证/未实现，
仅原生传输 fixture 验证通过，不能把本机普通模型的成功推广为所有原生账号通过。

## 后续：独立入口沙箱阻塞已修复

用户运行 `codex-codearts` 复现相同预检错误后，经系统管理员授权，使用
`python3 scripts/install-codex-sandbox.py --apply` 安装并加载 Ubuntu bwrap
AppArmor 配置 `/etc/apparmor.d/bwrap-userns-restrict`。全局用户命名空间限制
保持启用；未修改原 Codex 配置或会话，也未重启服务。

`codex-sandbox-preflight.py` 验证读取和 Python 执行成功、写入与网络访问
均被阻止，四项通过；启动器 `check_codex_sandbox()` 通过。
证据：`artifacts/codex-search/isolated-sandbox-check.json`。
因此上述沙箱预检阻塞已解除。该次验证没有调用模型；用户可重新运行
`codex-codearts`，隐藏输入网关密钥后继续独立会话。
