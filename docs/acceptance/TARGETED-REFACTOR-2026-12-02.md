# 定向整改验收 · 2026-12-02

整改前对照版本为私有定稿 `snapshot-2026-12-02`，提交 `39c14ee`。本轮在 Linux x86-64 隔离目录运行项目二进制，使用临时状态和模拟上游。[整改计划](../architecture/TARGETED-REFACTOR-PLAN.md)

## 旧版可以升级到定稿，再升级到 schema 16

| 起点 | 目标 | 结果 |
| --- | --- | --- |
| v0.5.0，schema 13 | 私有定稿，schema 15 | 通过 |
| 私有定稿，schema 15 | 本轮候选，schema 16 | 通过 |
| v0.5.0，schema 13 | 本轮候选，schema 16 | 通过 |

三条路径均启动了实际新旧进程。临时服务控制器执行停止、切换和重启，分别验证分组授权、密钥预算和模型 ID，演练七个中断点的向前恢复，并将升级前的备份还原到新目录。schema 15 的完整模型策略及空配置均保留原意，实际旧程序拒绝写入更新的状态文件。[升级验收脚本](../../scripts/unified-delivery.py) · [策略迁移用例](../../backend/internal/storage/reasoning_test.go)

## 默认档位与客户端显式档位各自生效

在 Chromium 编辑 `awsquick-fast`，保持「自定义上下文与输出」关闭，选择 `medium` 后保存并重新打开。界面回显 `medium`，六个数值字段仍由来源提供。重新选择「跟随上游」后，写入的默认档位为空。[浏览器用例](../../scripts/reasoning-smoke.cjs)

通过管理 API 保存同一配置后，普通模型目录、客户端配置和 Codex 目录均返回 `medium`。Chat Completions、Responses 和 Messages 各发送两次请求，模拟 AWS Quick 适配器均依次收到 `medium` 和客户端显式指定的 `high`。移除分组内唯一支持该档位的来源后，网关返回 400。来源限额更新能在客户端配置生效，缺少依据时客户端配置保留思考信息并省略限额。[网关集成用例](../../backend/internal/server/unified_reasoning_inheritance_test.go)

## 能力错误可定位，新增平台会进入检查

能力过滤用例分别覆盖工具明确不支持、图片声明缺失、输出上限过低及图片与工具分属不同来源。修改提示后仍使用原有 HTTP 状态与错误码。架构检查从实际适配器装配包读取平台依赖，现已覆盖 AWS Quick。新增的测试适配器被业务代码导入或跨平台导入时，检查均会失败。[能力过滤用例](../../backend/internal/catalog/unified_requirements_test.go) · [架构检查用例](../../tools/test_check_architecture.py)

本地 `make check`、OpenAPI 类型同步检查及隔离浏览器场景通过。
