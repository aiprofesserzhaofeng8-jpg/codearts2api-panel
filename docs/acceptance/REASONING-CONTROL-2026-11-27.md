# 思考控制首批实施与验收

日期：2026-11-27。工作区基线 `685dcfc`。源码首批已实现；运行服务仍为原部署，未替换服务或同步用户的常用 Pi 配置。

后续新增码道/WorkBuddy 两个来源，当前范围见 [R4 实施记录](REASONING-CONTROL-R4-2026-11-27.md)。本文保留首批验收结果。

## 使用方式

在模型页编辑原始来源的策略，将“思考控制”设为“已验证控制”。默认选“跟随上游”；需要服务端缺省档位时再选择 low、high 或 max。共享名称在“编辑统一模型 → 公共客户端策略”中设置，页面预览携带思考控制时会排除的来源。

首批支持 `teleagent/cn/chat-flash` 和 `mobileclaw/cn/glm-5.3` 的 Chat Completions 路径。两者都只开放 low/high/max，不开放 off。原始来源策略不会隐式开启共享名称策略，共享名称必须独立设置。没有控制字段、也没有配置默认档位时，保持原有路由。

部署候选版本并保存策略后，使用原客户端启动器或 Pi 同步命令更新配置：

```sh
python3 scripts/connect-client.py pi --url http://127.0.0.1:10087 --model teleagent/cn/chat-flash
python3 scripts/connect-client.py pi --url http://127.0.0.1:10087 --sync-models
```

新启动需通过环境变量 `CODEARTS_API_KEY` 或交互提示提供网关密钥；同步复用现有 `codearts-local` provider，且核对网关地址。同步保留其他 provider 和手工冲突，并在结果中报告 `reasoning_manual_conflicts`。需要 Pi 1.6.1 或更高版本。Pi 在切换模型时会调整旧会话的不可用档位：medium → high、xhigh → max、off → low；用 `/thinking` 确认当前有效选择。

## 已实现内容

- 精确来源、入口协议、档位、关闭状态和实测证据元数据；未知来源不宣称支持。
- `reasoning_policy.mode` 的 legacy/validated 模式及可选 `default_effort`；默认只填无显式控制的普通请求，摘要不继承普通请求默认。
- 请求候选收窄和 storage 原锁内复核；策略变化返回冲突，权限/来源变化由既有准入复核。不能换号逃逸到不兼容来源。
- Chat、Responses、Messages 控制意图解析；首批仅发布 Chat 编码契约。其他协议的未验证控制本地拒绝，原有无控制请求不受影响。
- 两个 Pi 配置入口统一生成 reasoning、精确 thinkingLevelMap 和 compat；受控模型输出预算不会被本地通用设置抬到服务端上限以上。
- 原始模型和共享模型编辑器、未知来源禁用及共享来源排除预览；管理 API 类型同步。
- 每尝试可选记录 `reasoning_requested`、`reasoning_effective`、`reasoning_encoded`、`reasoning_revision`。encoded 是交给传输层的值；网络请求是否到达由调用结果判断，未声称可观测上游内部计算强度。
- schema 12 → 13：旧策略保持 legacy，无新增默认。离线迁移检查识别 schema 12；不支持旧二进制读取 schema 13。

## 验证结果

| 验证 | 结果与范围 |
| --- | --- |
| `make check` | 通过：前端、API 类型、Go vet/测试、架构及项目规定的脚本检查 |
| 新增针对性 Go 测试 | 通过：两平台真实适配器对假上游；raw/共享、流式/非流式、非法值不调用上游、暂停后不回退、临时故障换号仍限定来源、策略更新复核、默认与摘要、schema 迁移与保存 |
| 启动器 Python 测试 | 25 项通过；含精确档位、撤回生成字段、保留手工设置、旧 Pi 拒绝写入、输出预算 |
| 实际 Pi 进程 → 假上游 | 6 项通过：low/high/max，以及 medium/xhigh/off 的调整；检查实际 Authorization 引用和出站 effort |
| Pi 摘要回归 | 通过：分段与合并、检查点、工具/文件追踪、取消/失败和普通请求隔离 |
| 浏览器 `reasoning-smoke` | 通过：原始/共享编辑保存、精确选项、未知来源门禁、排除预览；已查看桌面、手机和共享弹窗截图 |
| 真实上游 | 10 次成功，见下一节；候选代码经现有网关中继，不是生产部署验收 |
| 完整 race | 通过：首次进程退出 143 后，限制构建并行重跑完整套件通过；最终新增用例另行通过针对性竞态检查 |

新增入口：`backend/internal/server/reasoning_test.go`、`reasoning_mobileclaw_test.go`、`reasoning_live_test.go`，`backend/internal/requestpolicy/reasoning_test.go`，`backend/internal/storage/reasoning_test.go`，`scripts/pi/test_reasoning_client.py`，`scripts/reasoning-smoke.cjs`。

## 10 次真实调用的完整结果

候选测试装配使用隔离状态、合成账号和真实 TeleAgent/MobileClaw 请求编码器。编码后的请求经只监听本机的测试中继，带已有授权网关密钥调用原服务的精确来源 ID，由原服务完成真实上游认证。测试中继不更换运行凭据、不修改部署状态，也不扩大共享路由。真实调用照常消耗额度和写入原服务用量。

| 来源 | 入口/档位 | 输入 token | 输出 token | reasoning token |
| --- | --- | ---: | ---: | ---: |
| TeleAgent chat-flash | raw / default | 25 | 47 | 43 |
| TeleAgent chat-flash | raw / low | 25 | 6 | 2 |
| TeleAgent chat-flash | 共享 / high | 25 | 11 | 7 |
| TeleAgent chat-flash | raw / max | 25 | 30 | 26 |
| TeleAgent chat-flash | Pi → 共享 / high | 433 | 11 | 7 |
| MobileClaw glm-5.3 | raw / default | 25 | 43 | 40 |
| MobileClaw glm-5.3 | raw / low | 25 | 3 | 0 |
| MobileClaw glm-5.3 | 共享 / high | 25 | 10 | 7 |
| MobileClaw glm-5.3 | raw / max | 25 | 29 | 26 |
| MobileClaw glm-5.3 | Pi → 共享 / high | 434 | 3 | 0 |

合计输入 1067、输出 193、reasoning 158 token；reasoning 是输出的明细，不额外相加。所有回答完成并包含合成算术题的正确答案。未做档位质量/成本统计比较。

真实验证先发现两个测试/接入问题：MobileClaw 合成凭据缺少供应商字段，在调用上游前拒绝；Pi 通用输出预算覆盖导致共享模型能力门禁拒绝。前者修正夹具，后者修正受控模型的生成预算。失败的 Pi 请求和 MobileClaw 夹具请求没有到达上游；已通过的 raw 调用没有重复执行。最终只补测缺失项目，总计 10 次真实调用。

本机原服务 PID 1240060，端口 10087，运行二进制 `/opt/codearts2api/current/codearts2api-panel`。原服务版本未知；本次候选代码通过 Go 测试装配运行，没有将工作区版本冒充部署版本。

原始证据保存在 gitignored 的 `artifacts/reasoning-control/`：三份 live 日志、browser 结果和三张页面截图。正式验收摘要为本文，不依赖发布私有运行数据。

## 范围与后续

R0–R2 首批功能和 R3 隔离/中继真实验证已完成。原生直接部署后的验收仍属于发布阶段：部署负责人需先备份最新状态和账本，部署候选版本，显式启用策略，再同步实际 Pi 配置。schema 13 不能直接换回 schema 12 二进制。

R4 的其他来源仍按计划逐项验证，当前均不发布新的可控档位；Trae 保留“未证实”结论。首批能力是固定版本的精确通道契约，尚未实现账号间不同档位的细粒度目录。出现账号能力差异时应停用该控制声明并补充账号级证据，不以更宽泛型号猜测替代验证。

### 最终检查记录

- 完整 `make check` 退出 0：含前端构建/检查、API 类型、双平台 vet、全部 Go 测试、架构、控制台及既有脚本检查。收尾测试曾把不可调用模型的 profile 误期望为 200，已修正为现有权限契约的 403 并完整复验。
- 完整 `make race` 退出 0，使用 `GOMAXPROCS=2 GOFLAGS=-p=2` 限制并行；首次运行退出 143 的结果不作为通过证据。完整竞态运行期间新增的换号/可见但不可调用用例及目录投影修改，已用 `go test -race ./internal/server ./internal/catalog ./internal/requestpolicy -run Reasoning -count=1` 复验通过。
- `python3 -m unittest discover -s scripts -p test_connect_client.py`：25 项通过，包括能力变未知、退出目录、用途不兼容后的生成字段撤回。
- `node scripts/pi/codearts-compaction.test.mjs`：通过。实际 Pi 进程假上游测试与浏览器交互已通过，截图已检查。
- `git diff --check` 与本文、计划、架构目录索引的本地链接检查通过。

检查环境：Go 1.27.3、Pi 1.6.1、Linux。Go 命令通过 `GO=/home/white/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.3.linux-amd64/bin/go` 指定工具链。完整检查日志保存在本机 `/tmp/reasoning-check-final.log`、`/tmp/reasoning-race-bounded.log`；不含真实网关密钥。
