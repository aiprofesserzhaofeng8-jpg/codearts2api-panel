# 52 个正常来源的档位接入与部署

2026-11-27。候选版本：`v0.4.25-local.20261127210000`。已在本机受管服务完成部署，运行信息与验收见文末。

正常来源按用户确认的“合法档位请求成功”口径开放，不以非法字符串是否被上游拒绝作为门槛。47 个来源支持五档 low/medium/high/xhigh/max，5 个来源支持 low/high/max。完整清单与结果见[批测表](REASONING-LEVELS-ALL-2026-11-27.csv)。这些控制描述请求兼容性；没有测量档位间的质量差异。

## 使用

部署后，在模型页可选择已验证控制和默认档位；默认仍跟随上游。Pi 通过项目启动器读取 profile 或同步目录后获得该模型的可用档位。旧会话不可用的档位可能被 Pi 自动调整，切模型后用 `/thinking` 查看。

来源表固化于 [reasoning_sources.json](../../backend/internal/provider/reasoning_sources.json)，目录与原子准入继续共用 `VerifiedReasoning`。已测试的旧来源保留其 Responses、Messages 和关闭契约；本轮新增来源只开放已测试的 Chat effort。未扩展关闭、预算或 adaptive。共享路由继续按当前权限和精确来源筛选。

运行设置启用使用 [离线工具](../../backend/cmd/reasoning-enable/main.go)，在服务停写并备份后运行。保留已有客户端参数和默认档位；缺少原始策略时采用已有目录及公共资料推荐。共享名称只在全部启用来源都有客户端参数依据时保存公共策略。该工具不更改权限、账号或模型绑定。

部署前副本检查发现自动合并的客户端建议包含平台专用摘要关闭标志；离线启用工具仅在新建共享策略时去掉该平台标志，使策略满足现有共享模型约束。既有合并函数和原始来源摘要行为保持原合同。

## 验证和恢复

`make check build` 通过，包括前端、API 类型、Go vet/全套测试、架构和部署脚本测试。新增来源清单对照全部 52 行批测数据；Trae 原始/共享请求验证五档、缺省、流式/非流式编码及非法值门禁。针对 reasoning 的竞态检查通过。浏览器检查验证原始和共享模型的选择、默认值及保存。

部署流程复用 `panelctl.py upgrade --migrate-schema`，增加 12→13 的迁移包声明、升级及前向恢复识别。升级前停写并备份最新数据，保留原数据目录及旧程序。schema 13 启用策略后，旧 schema 12 程序不能读取；有新用量或凭据轮转时保留最新数据并向前修复，不能直接覆盖旧备份。


## 实际部署结果

- 本机服务：`codearts2api.service`，监听 `127.0.0.1:10087`，工作目录 `/opt/codearts2api`。
- 从 `v0.4.24-local.20261125122000` 升级至 `v0.4.25-local.20261127210000`，使用新前端和新服务源码，schema 12→13。
- 启用全部 52 个原始来源及 66 个共享名称的 validated 策略，缺省 effort 留空。共享策略均有参数依据，没有跳过项。不扩大分组权限或模型绑定。
- 服务健康：8 个账号、8 个 ready、132 个目录模型；受管升级工具已校验目标进程。原始来源 profile 52/52 均返回正确的已启用模式及档位列表。当前调用密钥的公开模型目录可见 39 个已启用条目；此数受分组和兼容别名折叠影响。
- 上线后真实调用：CodeArts Kimi-K3 medium、WorkBuddy GLM-5.4 xhigh、TeleAgent chat-lite max、MobileClaw GLM-5.3-Flash low、Trae Kimi-K2.6 high，以及共享名称 OpenPangu-2.1-Pro medium，六次均正常结束且答案正确。
- 实际 Pi 通过项目启动器读取线上共享名称 `kimi-k3` 的 profile，在临时客户端目录选择 xhigh 并完成真实回答。没有改动用户现有 Pi 配置；现有配置可用 `python3 scripts/connect-client.py pi --url http://127.0.0.1:10087 --sync-models` 获取新档位。
- 设置启用前的最新 schema 13 备份：`/opt/codearts2api/backups/before-reasoning-enable-1795783207731048575.tar.gz`。受管升级还另存 schema 12 的升级前备份和原数据目录。备份由管理员权限保护。
- 脱敏检查与运行结果保存在本地 `artifacts/reasoning-deploy/`；部署恢复记录位于 `/opt/codearts2api/reasoning-deploy-result.json`。
