# 让 Pi、Claude Code 与 Codex 使用分组授权的搜索服务

在管理员面板打开「配置 → 外部搜索」，点击「添加搜索服务」。Brave、Tavily、Exa 和 DeepSeek 使用服务商 API Key。SearXNG 使用已启用 JSON 输出的搜索地址。可以给同一服务商添加多条配置。

1. 保存后点击「测试」。测试会向所选服务发送一次真实查询，可能产生费用。
2. 启用服务。需要自动切换时勾选「按剩余额度自动选择」，固定使用一家时点击该行的「设为默认」。进入「账号分组」，编辑客户端密钥所属的分组，勾选允许使用的搜索服务并保存。
3. 在 Pi 所在机器的项目目录执行安装命令，然后重启 Pi 或执行 `/reload`。选择通过网关配置的 `codearts-local` 或 `codearts` 模型。

```sh
python3 scripts/connect-client.py pi --install-web-search
```

安装命令同时安装 `web_search` 和 `web_fetch`。手动安装时，把同版本的 `scripts/pi/codearts-web-search.ts` 和 `scripts/pi/codearts-web-fetch.ts` 复制到 Pi 的 `extensions/` 目录。重启 Pi 或执行 `/reload` 后，按 `Ctrl+O` 可展开搜索或抓取结果。

搜到链接后，可以让任意模型用 `web_fetch` 读取公开网页正文。默认返回 Markdown 和前 20000 个字符，也可选 `text` 或 `html`。将返回的 `next_start` 用作下一次的 `start` 可以继续阅读。每次从 Pi 所在机器直连，限时 30 秒、最多 5 次跳转、响应最多 5 MiB。它不读取 HTTP_PROXY 等代理环境变量，不执行 JavaScript，不支持 PDF，也不解压内容。依靠 JavaScript 渲染的单页应用可能只有页面外壳。

在 Pi 输入「请用 web_search 搜索 arXiv 上的 Attention Is All You Need，并给出来源」。工具返回标题、来源链接和摘要。服务商密钥由网关持有，Pi 沿用模型已有的网关密钥。卸载项目扩展可运行 `python3 scripts/connect-client.py pi --remove-web-search`。自定义 Pi 配置目录可用 `--pi-models-file /path/to/models.json` 指定。

其他客户端可以直接发送以下请求。用部署地址替换本地地址。省略 `service_id` 使用默认服务，显式选择其他配置时填写该服务的 ID。

```sh
curl http://127.0.0.1:10087/v1/search \
  -H "Authorization: Bearer $CODEARTS_API_KEY" \
  -H 'Content-Type: application/json' \
  --data '{"query":"Attention Is All You Need site:arxiv.org","max_results":3}'
```

自动选择会优先使用剩余月额度较多的配置，月额度为 0 的配置按列表顺序兜底。停用、到期、本地额度用尽、代理停用或到期的配置会被跳过。指定代理出现连接故障时，同一代理冷却 5 分钟。单次服务失败会退还本地预留并尝试其他授权配置。显式指定服务或使用固定默认服务时，直接返回该服务的结果或错误。

自动模式遇到连接失败、超时、无效响应、HTTP 429 或 5xx 时，会在 60 秒内优先选择其他可用服务。HTTP 401、402、403 的冷却期是 5 分钟，面板会显示本地结束时间。所有可选服务都在冷却时，网关按原来的额度规则继续选择。固定服务仍可调用，调用成功或管理员测试成功即可清除该服务的冷却。冷却保存在服务进程内存中。

月额度按配置单独计算，以 UTC 每月 1 日为起点。面板统计经过本网关且设有月额度的查询，无法反映其他应用消耗的供应商余额。预留在请求发出前保存，意外断电可能保留在途查询的预留。到期时间在面板中按浏览器本地时间填写。

管理员承担外部搜索费用。搜索占用用户请求次数和并发额度。收到 403 时检查密钥绑定和分组授权，默认服务缺失时由管理员重新指定。删除服务会同时移除对应授权。模型渠道原生搜索继续使用各自的模型协议和权限。

## 升级已有实例

搜索池使用 schema 17，受管安装从 schema 13–16 升级时使用带有相应迁移声明的安装包，并传入 `--migrate-schema`。原有默认搜索服务和分组授权会保留。

历史版本从 schema 11 升级到 12 前停止写入并备份完整数据目录。受管安装使用候选发布包的 `panelctl upgrade --migrate-schema` 流程。迁移后外部搜索配置和授权从空列表开始。先在隔离实例验收，再切换实际服务。原有平台搜索设置仍从原入口读取。

## Claude Code

配置默认搜索服务并授权密钥分组后，Claude Code 内置 **WebSearch** 可以直接使用。
输入“使用内置 WebSearch 搜索 Attention Is All You Need，并给出来源链接”。
无需为此安装 MCP；已有客户端继续连接网关 `/v1/messages`。

网关按 Sub2API 的方式适配客户端发出的独立 `web_search_20250305` 请求，
执行默认外部搜索服务，再返回 `server_tool_use`、`web_search_tool_result`
及来源摘要。支持 JSON 与 SSE。这里的“内置”指 Claude Code 的工具入口；
实际搜索使用管理员设置的固定服务或自动选择策略。
已有原生协议适配器继续走原来的转发路径。

兼容入口支持仅声明一个 `web_search_20250305` 工具的独立文本查询及正整数
`max_uses`（每次执行一次搜索）。混合工具、域名过滤和地理位置选项返回明确
错误。默认服务缺失、分组未授权或上游失败也返回错误，不伪装成空结果。
搜索沿用独立搜索的请求次数、用户并发与日志规则，不重复预留模型预算。

项目启动器仍附带可选 `codearts-search` MCP：

```sh
python3 scripts/connect-client.py claude --model kimi-k3
```

`--search-provider teleagent`、`mobileclaw` 或 `workbuddy` 只选择 MCP 的平台
搜索入口，不改变内置 WebSearch 的默认服务。对应开关与分组权限仍生效，
失败不会换服务重试。

## Codex

```sh
python3 scripts/connect-client.py codex --model kimi-k3 -- -c model_auto_compact_token_limit=45000
```

新版网关配合 Codex 0.172.0 提供内置 `web.run`，不需要 MCP。启动器根据
`/v1/client-profile` 中的 `codex.standalone_web_search` 启用 live 搜索、
`features.standalone_web_search` 和 provider 的 `supports_standalone_web_search`。
已有手动配置的 Codex 需要设置这三项并连接同一网关；运行中的旧会话应重启。

普通模型的独立查询经 `/v1/alpha/search` 使用默认外部服务，仍需分组授权。
单次支持 1–4 条 `search_query`，返回标题、URL、摘要和独立引用标识。
一批查询占用一次客户端请求额度及并发，服务商可能按每条查询计费。
批内失败会停止后续查询并返回错误，不把部分完成伪装成全批成功。
暂不支持 open/click/find、图片/金融/天气等专用查询以及域名、时间、地域筛选。

ChatGPT 模型的原生独立搜索不依赖外部服务授权，按模型权限转发其原生协议。
此入口不提供 token/费用回执，因此沿用原生搜索限制：有 token/金额预算或
钱包的用户/密钥不可调用，必须使用可表达的请求次数预算。普通外部搜索
仍沿用既有外部搜索预算规则。原生工具端点拒绝不会使模型凭据失效；
原生 PAT 的 Responses 搜索回退未在此版本实现。

上例压缩阈值避免当前 Kimi profile 的 1024 阈值造成重复搜索，仅影响本次
进程。真实搜索结果及本机 shell 沙箱预检的独立限制见
[验收记录](acceptance/CODEX-BUILTIN-SEARCH-2026-11-28.md)。
