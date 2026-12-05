# WorkBuddy 冷却与管理员健康统计验收

基线为 `f452bc3`。测试使用临时状态、两个合成账号和回环 HTTP 上游。页面验收使用隔离管理员会话与 Chrome。

## 网关返回与选号

在修复前，上游指定等待 80 秒，429 路径写入 60 秒冷却。503 路径连续两次调用 A，客户端收到 502。修复后，两种状态均只调用 A、B 各一次，仅 B 的正文交付客户端。日志为一个成功请求、两次上游尝试。带期限的流内业务码 6004 和 6021 分别按 429 和 503 写入冷却。

账号 A、B 都限流时，客户端收到本次尝试中最早的恢复期限。三个协议分别验证了交付正文或工具片段后再出现 6004 的情形。客户端保留已收到的片段，网关一次调用后以协议错误结束，日志记录 429。整秒 1000 收到 60 秒期限的截止时间为 1060，1000.4 收到相同期限为 1061。选号在截止前一秒跳过 A，截止时恢复资格，A 的其他模型仍可用。

网关测试见 [WorkBuddy 期限回归](../../backend/internal/server/workbuddy_retry_after_test.go)、[无期限短重试](../../backend/internal/server/workbuddy_recovery_test.go)和[选号边界](../../backend/internal/storage/model_deadline_test.go)。

## 管理员运行日志

24 小时固定账例实测如下。管理员按 G1 筛选后得到 2 个请求、3 次尝试，最终成功率 2/2，首次成功率 1/2。

| 指标 | 页面实测 |
|---|---|
| 逻辑请求、上游尝试、客户端拒绝 | 5、5、1 |
| 最终成功、首次成功、补试成功 | 3/5、2/4、1 |
| 首响应 p50、p95（2 个样本） | 100 ms、400 ms |
| 请求总耗时 p50、p95（5 个样本） | 500 ms、1200 ms |
| A 首次成功、尝试成功 | 1/3、1/3 |
| B 首次成功、尝试成功 | 1/1、2/2 |

7 天视图使用 10 万条保留记录，显示实际起点和截断提示。打开第二页及刷新后，总览一致。1 小时空窗样本为 0，分位数显示“—”。普通用户访问统计接口返回 403，匿名返回 401。请求进行中调整密钥分组，随后删除密钥，历史仍归原分组。schema 17 的基线程序实读新快照、重放新账本，得到原有的两条记录。

复测从仓库根执行，Go 版本依照 `backend/go.mod`。

```sh
make frontend
(cd backend && go test ./internal/server ./internal/storage ./internal/providerhttp ./internal/workbuddy ./internal/usage)
(cd backend && CODEARTS_HEALTH_BROWSER=1 go test ./internal/app -run '^TestPassiveHealthBrowser$' -count=1)
python3 scripts/check-workbuddy-clock.py
python3 scripts/check-health-schema17.py
python3 tools/check_api_types.py
make check
```

浏览器用例生成 `artifacts/passive-health/logs.png`。前端类型检查及 71 个前端测试通过。工作区的整体检查曾在第三方桥接代码的来源清单校验失败，涉及 `backend/internal/responsescompat/chatcompletions_responses_bridge.go` 的已有改动。基于计划基线单独组装两批改动后，完整 `make check` 和隔离 Chrome 验收均通过。可应用到干净的 `f452bc3` 的补丁位于 `artifacts/passive-health/workbuddy-health.patch`。当前混合工作区仍受上述桥接校验影响。

[结算入口归类表](../../backend/internal/server/health_inventory_test.go)覆盖 Chat、Messages、Responses、SystemOne、两类搜索、成长和前置拒绝路径。新增结算入口须登记其统计归属。统一模型有两个获准 WorkBuddy 来源时，网关在两者都限流、其中之一停用、并发已满、处于流冷却四种情况下均产生零次上游调用。只有纯限流返回 429，等待值取两个来源中的较早期限。

所有经 provider.Error 分类且附有有效期限的上游 503 都向客户端返回 503，覆盖 WorkBuddy 以外的平台。工作区发布分支为 `release/workbuddy-health`。
