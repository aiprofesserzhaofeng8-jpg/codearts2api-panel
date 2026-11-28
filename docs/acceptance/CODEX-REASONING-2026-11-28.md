# Codex 思考强度验收（2026-11-28）

已部署 `v0.4.30-local.20261128174500`，`codearts2api.service` / `127.0.0.1:10087`
健康。受管升级保留旧程序和升级前备份，schema 不变。

## 实现与使用

Responses 档位复用 Pi 已确认的精确来源列表，三档/五档保持区别。
沿用已有 Sub2API 桥的 `reasoning.effort` → `reasoning_effort` 转换，
补齐能力声明、路由准入与 profile 投影。已有原生 Responses 控制优先；
新增桥接只声明 effort，不扩展 off/none、预算或 adaptive。

启动器传递已验证的服务端默认档位，用户可覆盖当前进程：

```bash
codex-codearts -c 'model_reasoning_effort="high"'
```

独立入口默认 kimi-k3，支持 low、medium、high、xhigh、max。
原 Codex 配置和会话不变。本次未实现菜单的模型目录展示，使用上述参数。
通用启动命令见 [客户端指南](../CLIENTS.md)。

## 验证结果

- 52 条接纳来源的 Responses / Pi 档位一致性检查通过。
- Trae 五档直接/共享路由、流式/非流式、缺省控制、实际编码及非法值拦截通过。
- MobileClaw 三档成功，medium 被拒绝；原生 Responses、Pi、Messages 回归通过。
- 真实 Codex 0.172.0 连接隔离 fixture，五档均正确发送；搜索闭环也保留 high。
- `make check build`、专项 race、29 个启动器测试与 Codex fixture 测试通过。
  日志：`artifacts/codex-search/reasoning-check.log` 和 `reasoning-race.log`。
- 部署后真实 Codex / kimi-k3，临时 CODEX_HOME 与工作目录，read-only、
  空 MCP、压缩阈值 45000。五档各一次 Responses 请求，均退出 0：

| 档位 | HTTP | 回答 |
| --- | --- | --- |
| low | 200 | OK |
| medium | 200 | OK |
| high | 200 | OK |
| xhigh | 200 | OK |
| max | 200 | OK |

逐档原始日志：`artifacts/codex-search/reasoning-live-{档位}.log`；对应 JSON
保留抓包摘要。low/medium/high/xhigh 摘要由日志重建，max 为完整客户端记录。
测试脚本最初复用了搜索 JSON 输出路径，已修正；原搜索摘要由保留的
`live.log` 重建，其搜索原始日志未受影响。

这些结果验证参数传递和成功请求。本次没有重测所有平台/模型，也没有
用短回答推断档位间的质量或耗时差异。
