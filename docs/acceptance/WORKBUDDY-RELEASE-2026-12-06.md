# WorkBuddy 发布分支验收

本文记录来源分支。生产快照重建与本地发布包的验收见[生产线验收](LIVE-WORKBUDDY-2026-12-06.md)。

分支 `release/workbuddy-health`，worktree `/tmp/wb-release`，基线 `f452bc3`，schema 17。此次只在隔离环境验证，未部署，未调用真实上游。[129 个文件的归属、排除项和各提交文件列表](WORKBUDDY-RELEASE-INVENTORY-2026-12-06.md)

四个实现提交依次为 `faf73df`（批次 1、2）、`36e9033`（批次 3）、`639cf8f`（批次 6）和 `06842fd`（桥接）。文档单独提交以记录这四个不可变版本。基线与第三个提交之间的 Responses 桥接包完全相同，第四个提交的补丁已在基线索引上通过独立应用检查。

## 发布判定

截断行为与固定版本 `ba81c7f` 一致。流式终态为 `response.completed`，响应状态为 `incomplete`。合法工具输入完成交付，半截参数保留为不可执行的 incomplete 项。非流式截断仅保留合法调用。改用 `response.incomplete` 事件留待升级到更新的上游版本时另行立项。

本次完整兼容脚本通过，99 项测试、0 项失败（34 秒）。同一候选版本通过 `make check`（136 秒）及 `make race`（481 秒）。

## 修正及范围

- 仅无显式期限的 WorkBuddy 500/502/503/504 使用最多五秒的短冷却。移除补丁中的 Kiro 错误码分支。显式期限的 provider 503 适用于所有平台，通过现有平台测试。
- 尝试记录包含账号和模型，平台字段只在请求级存在。跨来源换号时无法从请求确定每次尝试的平台，无前缀且不同于请求型号的尝试保留既有 CodeArts 归类。
- 六个平台的入口均验证限流后成功恢复。TeleAgent、Trae 和 OfficeAce 走回环 HTTP，CodeArts 覆盖流式和非流式，Bedrock 和 Cline 覆盖 HTTP 错误转 429，Cline 另覆盖 HTTP 200 首帧错误。退出冷却的边界与调用次数见[入口用例](../../backend/internal/server/adapter_deadline_test.go)。A4 的多账号换号、最早期限、已交付禁止重放和资格隔离由 WorkBuddy 及共享调度用例覆盖。
- 桥接补了只有推理、预留但未填充索引、迟到与缺失调用 ID 的用例。发现并修复了终态空项、宣告顺序和空白推理兼容。保留正常纯推理的可见文本回退，两个截断原因均逐项校验参数，合法参数完成交付。行为审查与测试后更新来源清单。[桥接回归用例](../../backend/internal/responsescompat/incomplete_tool_test.go)
- 仓库贡献指南实际位于 [.github/CONTRIBUTING.md](../../.github/CONTRIBUTING.md)。归属盘点在提取过程中按符号进一步校正。未纳入的修改保留在原工作区。

## 命令、版本与结果

Go 为 1.27.3。以下 `$GO` 为 `/home/white/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.3.linux-amd64/bin/go`，其目录已加入 PATH。Go 测试从 backend 执行，其余从仓库根执行。耗时为各次命令的墙钟整秒，包含 Go 的正常测试缓存。详细日志在 worktree 的 `artifacts/release/`。

| 版本 | 命令 | 结果 | 秒 |
|---|---|---|---:|
| 第一批候选 | `make frontend` | 通过 | 7 |
| faf73df | `go test ./...` | 通过 | 114 |
| 36e9033 | `go test ./...` | 通过 | 129 |
| 36e9033 | `go test ./internal/storage -count=1` | 通过 | 13 |
| 36e9033 | `make race GO=$GO` | 通过 | 496 |
| 36e9033 | `python3 scripts/check-health-schema17.py` | 通过 | 4 |
| 639cf8f | `go test ./...` | 通过 | 113 |
| 第六批候选 | `go test ./internal/server -run 'Test(AdapterDeadlineHTTP\|CodeArtsChatDeadlineHTTP\|ClassifiedDeadlineRecoveryHTTP\|WorkBuddyExplicitDeadlineFailover)'` | 通过 | 5 |
| 06842fd | `go test ./...` | 通过 | 121 |
| 06842fd | `make check GO=$GO` | 通过 | 142 |
| 06842fd | `make race GO=$GO` | 通过 | 492 |
| 06842fd | `python3 scripts/check-workbuddy-clock.py` | 通过 | 6 |
| 06842fd | `python3 scripts/check-health-schema17.py` | 通过 | 6 |
| 06842fd | `python3 tools/check_api_types.py` | 通过 | 3 |
| 06842fd | `CODEARTS_HEALTH_BROWSER=1 go test ./internal/app -run '^TestPassiveHealthBrowser$' -count=1` | 通过 | 2 |
| 06842fd | `python3 scripts/check-sub2api-compat.py` | 失败，旧版有一个断言失败 | 2 |

完整上游测试初次用时 34 秒并发现两项差异。提交 06842fd 修复了空白推理兼容。本地 `make check` 包含兼容源码清单校验，完整上游测试另列。Chrome 验收使用临时管理员和合成数据，截图位于 `artifacts/passive-health/logs.png`。

## 部署前由运维确认

1. 核对受管服务的 PID、可执行文件路径、cwd、监听端口、启动参数和实际状态文件。
2. 记录当前二进制版本和恢复入口，在同一一致性点私下备份状态与账本，确认恢复权限与路径。回滚使用兼容 schema 17 的旧二进制，保留最新凭据代际及结算记录。
3. 确认管理登录页经 HTTPS 反代或隧道的公网暴露范围，按第五批安排双因素认证。
