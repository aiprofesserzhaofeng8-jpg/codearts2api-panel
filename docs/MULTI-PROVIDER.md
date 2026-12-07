# 多上游：码道、WorkBuddy、Trae、Qoder、Kiro、ChatGPT 与 Claude

此功能位于 `develop`，版本 `0.3.0-dev`。`v0.1.0` 标签固定原码道版本。

## 使用入口

账号池统一使用「添加账号」入口。在同一个弹窗先选择华为云码道、WorkBuddy、Trae、Qoder、Kiro、ChatGPT 或 Claude，再选择浏览器授权或凭据导入，点击下一步进入对应表单。平台选择本身不会生成授权链接或保存账号；上一步和关闭会取消当前未完成的授权，并清空已粘贴的凭据。Qoder 的使用与验证范围见 [Qoder 上游](QODER.md)。Kiro 使用与限制见 [Kiro 上游](KIRO.md)，使用 AWS 地区，不能标成国内/国际版。WorkBuddy 可选择国内或国际地区：

1. 生成授权链接。
2. 复制链接到另一个浏览器登录；面板不自动导航、不自动保存账号。
3. 返回点击「检查授权信息」。回调地址可选，但如填写必须匹配本次 state。
4. 核对账号预览，点击「确认保存账号」。已有同地区账号须明确确认覆盖。

也可在第一步选择「凭据导入」，导入 WorkBuddy 的扁平 JSON 或 `auth` / `account` 嵌套凭据；包含访问令牌、续期令牌、过期时间和 UID。导入先向官方账号接口核对身份，再原子保存。码道的本机导入、手工 STS / AK/SK 和 session JSON 也收进统一入口。凭据不会出现在账号列表或普通 `/v1/*` 接口中，只有管理员显式导出才能得到完整值。

没有自动搬迁另一个 WorkBuddy2API 服务的账号。对使用一次性轮转 refresh token 的同一份登录凭据，应确定由哪个网关负责续期，避免两个独立进程争用。同一服务内部通过账号锁与代际检查协调刷新。

## 模型路由

以下为原始型号直调规则。分组内可配置 `deepseek-4.1-flash` 这样的统一名称，将多个平台的型号共同纳入选号，详见 [分组统一模型](GROUP-MODELS.md)。

| 请求模型 | 目标 |
| --- | --- |
| `deepseek-v4.1-flash` 等原有裸名 | 码道，保持原客户端行为 |
| `codearts/deepseek-v4.1-flash` | 显式码道，转换为原上游模型 ID |
| `workbuddy/cn/<上游模型ID>` | WorkBuddy 国内账号 |
| `workbuddy/global/<上游模型ID>` | WorkBuddy 国际账号 |
| `trae/cn/<config_name>` | Trae 国内 CN/SOLO 原生通道 |
| `qoder/cn/<chat目录key>` | Qoder 国内账号 |
| `qoder/global/<chat目录key>` | Qoder 国际账号 |
| `kiro/us-east-1/<modelId>` | Kiro 美国地区账号 |
| `kiro/eu-central-1/<modelId>` | Kiro 欧洲地区账号 |
| `chatgpt/global/<model-id>` | ChatGPT / Codex 或官方 OpenAI API Key |
| `claude/global/<model-id>` | Claude OAuth 或官方 Anthropic API Key |
| `officeace/cn/<model-id>` | 华为云 OfficeAce（云果办 / AgentArts）；[接入说明](OFFICEACE.md) |
| `raccoon/cn/<model-id>` | 商汤小浣熊（SenseTime Raccoon）；[接入说明](RACCOON.md) |
| `teleagent/cn/<model-id>` | 电信 TeleAgent；[本机浏览器登录、凭据导入与范围](TELEAGENT.md) |
| `trae/global/...` | 国际版尚未接入，拒绝调用 |

WorkBuddy 模型来自该地区的上游目录，不在没有账号时虚构可用模型。保存账号后面板会刷新目录，也可手动刷新。各上游刷新结果独立保留；一个目录更新不会覆盖另一个上游或地区。

三种客户端接口共用提供方路由：`/v1/chat/completions`、`/v1/responses`、`/v1/messages`。对外模型名带前缀，发给 WorkBuddy 的模型名去掉前缀。选号、粘性会话、凭据和健康状态按上游及地区隔离；明确前缀不能通过别名或强制模型静默转到其他上游。

## 用量与价格

账号池和用量页提供上游筛选。新请求记录 `provider` / `scope`；旧记录缺省视为码道。WorkBuddy 国内和国际的模型价格以完整模型名分别设置，不继承码道同名模型价格。上游 usage 缺失时继续按现有规则标记未知，费用预算不会把未知成本算成免费。

WorkBuddy 的个人积分包可读取；企业积分和达到查询分页上限的情况明确显示未提供完整额度，不伪造零余额。账号右侧「每日签到」及开启后的自动领取排程已接入 WorkBuddy 个人账号与 Trae 国内账号，按 UTC+8 日期去重，失败后等待 30 分钟再试。成长任务、邀请、学生认证及其他限时活动不包含在每日签到中。

账号池选择 WorkBuddy 后显示「成长任务」集中入口，支持国内个人账号的全部/单账号查询、接取及批量领取；账号行的「更多 → 成长任务」保留。GLM-5.2 体验和对话次数任务可通过真实对话自动完成、核验和领奖，其余显示官方操作指引。同一弹窗最多两个账号并行，同账号逐项串行，与每日签到状态独立；真实对话消耗积分并写入用量日志。范围、接口与维护边界见 [成长任务说明](WORKBUDDY-GROWTH.md)。

客户端推荐参数可从 WorkBuddy 返回的上下文/输出元数据生成保守建议；没有元数据时不猜测。WorkBuddy 默认不启用码道专用摘要改写；管理员也不能配置跨上游的摘要备用模型。Pi 的码道恢复适配不会错误应用到带 WorkBuddy 前缀的模型。

## 开发边界

- `internal/provider`：上游无关的模型、身份、请求、错误和 Adapter / BrowserLogin 接口。
- `internal/workbuddy`：原生 HTTP、授权、续期、模型目录、流式响应与积分读取；固定官方端点，不接受凭据 JSON 指定任意请求主机，拒绝携带凭据的重定向。
- `internal/server/providers.go`：适配器注册、凭据续期协调、统一转发及模型刷新。
- `internal/store`：按 provider/scope/external_id 区分账号；新 credentials 为独立不透明 JSON，不把 WorkBuddy token 填进码道 AK/SK。
- 码道沿用已验证的签名、桌面登录态及 Manager 路径；旧账号结构所在包名暂时保留，以减少迁移改动。

Trae CN/SOLO 实现 Adapter、BrowserLogin 和 CallbackLogin，通过粘贴带 trace 的本机回调完成预览；详细凭据格式、协议范围及未完成的真实账号验收见 [TRAE.md](TRAE.md)。

## 验证与迁移

当前状态格式为 schema 6（含分组统一模型），旧记录字段自动补默认语义；版本 0.1 的程序会拒绝读新版文件。升级前备份，回退需同时处理状态版本，且不得盲目恢复已经轮转过的旧令牌。

自动化覆盖：三种 API 的流式/非流式请求、provider/地区选号隔离、命名空间模型路由、用量过滤、登录预览和显式保存、重复确认与删除后重放、导入身份检查、续期并发和取消、凭据快照/CAS、错误脱敏、重定向拒绝和截断流不重放。

界面验证：`CODEARTS_TEST_BASE=http://127.0.0.1:10088 node scripts/providers-smoke.cjs`，使用模拟数据，不添加真实账号。Trae 界面验证另见 `scripts/trae-smoke.cjs`。原码道与 WorkBuddy 流程也必须继续通过。

已验证国内与国际官方设备授权入口可返回合法链接。2026-10-29 已使用导入账号验证 WorkBuddy 额度与每日签到：上游确认成功，余额由 1999 增至 2099。Trae 最初领取返回业务码 9074；匹配 SOLO 产品来源并导入用户 Windows 官方客户端的真实设备信息后领取成功，余额由 499.63 增至 599.63。真实模型生成和到期续期仍需单独验收。

## WorkBuddy 专用功能

已接入 `/v1/search/messages`、custom/passthrough 系统提示词和可关闭的出站指纹清洗。配置入口为「配置 → WorkBuddy」，搜索遵守分组、并发和请求次数预算；启用 Token/USD 预算的密钥因无搜索计费回执而拒绝搜索。接口示例、默认值和验证边界见 [WorkBuddy 专用功能](WORKBUDDY-FEATURES.md)。

提示词、指纹清洗与各平台搜索入口的配置和维护方式见 [平台能力](PROVIDER-FEATURES.md)。CodeArts/Trae 搜索使用独立 SearXNG，需先配置服务；WorkBuddy 继续走原生搜索。

ChatGPT 和 Claude 的认证、模型来源及参数边界分别见 [CHATGPT.md](CHATGPT.md) 与 [CLAUDE.md](CLAUDE.md)。两个平台各自使用官方端点，不将订阅和 API Key 计费混为一谈；未实现余额查询时显示未知。

各平台按实际单位显示积分余额或订阅使用窗口，见 [账号额度与用量](ACCOUNT-QUOTAS.md)。
