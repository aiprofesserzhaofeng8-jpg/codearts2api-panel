# 商汤小浣熊（SenseTime Raccoon）接入说明

独立的 `raccoon` 适配器支持商汤小浣熊（`xiaohuanxiong.com`）原生反代，支持浏览器授权回调登录、凭据 JSON 导入、自动续期、可信设备绑定与心跳、动态模型目录、积分/每日池查询及每日签到（含桌面端与移动端首登奖励补领）。协议来源与第三方许可见 [UPSTREAM.md](../backend/internal/raccoon/UPSTREAM.md) 与 [THIRD-PARTY-MIT.txt](../licenses/THIRD-PARTY-MIT.txt)。

## 接入方式

1. **浏览器授权登录**：面板生成 `xiaohuanxiong.com/code/authorize` 链接，在浏览器完成授权后将 `office-raccoon://auth/callback?code=...&state=...` 完整地址粘贴回面板完成单次换码。
2. **凭据 JSON 导入**：支持导入包含 `access_token` / `refresh_token`（兼容 `access` / `refresh` 字段名）的 JSON 凭据。

## 协议与能力声明边界

- 上游推理：`POST https://xiaohuanxiong.com/api/web/llm/v2/chat/completions`（通过网关统一兼容 Chat Completions、Responses、Anthropic Messages）。
- 原始模型调用名为 `raccoon/cn/<模型ID>`，同时兼容 `raccoon/<模型ID>` 简写。
- **能力声明**：仅采用 `/api/web/llm/v2/model_catalog` 明确返回的元数据；目录缺失的 `context` 与 `max_output` 保持 `0`（未知），不内置静态兜底表，目录返回空时报错并由上层保留旧目录。`image_input` 与 `tool_calling` 仅读取目录结构化布尔或模态字段，不根据模型名或 `tags` 关键字推断，未声明时留空（未知），由管理员按需在面板中显式声明。
- **思考档位（声明式）**：当前目录能力状态保持 `declared`（未加入 `VerifiedReasoning`）。模型在 `/model_catalog` 的 `params.raccoon_thinking` 中声明的档位写入 `provider.Model.Reasoning`（`upstream_declared`），并与管理员策略的 `DeclaredEffortLevels`（`admin_declared`）经 `catalog.SourceReasoning` 合并。请求携带 `reasoning_effort` 时，仅当该值严格位于已声明档位列表内才写入 `raccoon_thinking_level` 并移除 `reasoning_effort`；未传时不发送 `raccoon_thinking_level`；未声明档位或取值不在声明列表内时直接返回 400，不静默降级、不猜测映射、不发起上游请求。同时剥离易触发上游报错的 `temperature` 字段。
- **错误处理与冷却**：命中 `200109` 临时限制时写入 3 小时 `RetryAt` 静默冷却；命中 `200103` 并发限流时短退避不罚号；命中 `14018` / 积分耗尽时冷却至次日东八区 04:00；参数错误优先按业务码识别。对外错误仅返回固定文案与业务码，不透出上游原始错误正文。

## 桌面客户端模拟与设备绑定（管理员须知）

启用商汤小浣熊账号前，请管理员知悉以下与桌面客户端指纹及可信设备相关的行为与风险：

1. **桌面客户端请求头模拟**：[`backend/internal/raccoon/client.go`](../backend/internal/raccoon/client.go) 的 `applyDesktopHeaders` 与 [`backend/internal/raccoon/device.go`](../backend/internal/raccoon/device.go) 的 `ensureDeviceID` / `stableClientDeviceID` 会在认证、模型目录、推理请求、积分查询和设备接口中模拟官方 Windows 桌面客户端身份，携带 `User-Agent: Raccoon Work/1.1.5 (Windows)`、`x-client-name: @raccoon/office-desktop`、`x-client-platform: desktop-windows-x64`、`x-client-version: v1.1.5`、`x-client-channel: official`、`X-Raccoon-Language: zh` 以及按账号派生的确定性 `x-client-device-id`。
2. **可信设备绑定与心跳保活**：
   - 在浏览器回调登录（[`login.go`](../backend/internal/raccoon/login.go) → [`device.go`](../backend/internal/raccoon/device.go) 的 `BindDevice`）及每日签到（[`quota.go`](../backend/internal/raccoon/quota.go) 的 `ClaimDaily`）时，若上游 `/api/web/auth/v1/user_info` 返回 `trusted_device.bound=false`，适配器会自动调用 `POST /api/web/auth/v1/devices_current_bind` 将上述虚拟桌面设备绑定为该账号的「可信设备」（上游将每日 300 积分发放资格与可信设备绑定关联）。
   - 在令牌自动续期（[`refresh.go`](../backend/internal/raccoon/refresh.go) 的 `Refresh`）及每日签到（[`quota.go`](../backend/internal/raccoon/quota.go) 的 `ClaimDaily`）时，适配器会调用 `POST /api/web/auth/v1/devices_current_heartbeat` 周期性上报设备在线心跳。
3. **账号风险披露**：
   - **多处并发绑定与心跳风控**：同一商汤小浣熊账号若同时在官方桌面客户端与本面板（或多个部署实例）并发绑定设备或上报心跳，可能被上游识别为异常客户端行为并触发风控（例如返回业务码 `200109`「账号临时限制使用」，甚至导致账号受限或封禁）。
   - **可信设备强关联与环境变更风险**：可信设备与账号状态强关联；迁移服务器、切换出口 IP、或重新导入不含原 `client_device_id` 的凭据可能导致设备环境变化，从而触发上游重新验证、登录态失效或每日积分无法正常发放。
   - **持续心跳与离线重绑**：心跳会在续期与签到期间持续发送，而非一次性只读操作；账号长期离线或 `refresh_token` 失效后，需要重新走授权登录并可能再次触发设备绑定。
   - **上游策略变动风险**：上述桌面客户端版本头（`v1.1.5`）和设备接口基于逆向协议整理，非官方公开 API 契约，上游升级客户端校验或风控策略后可能随时失效。
4. **默认启用状态与管理员控制**：
   - 服务端默认注册 `raccoon` 适配器，但在**未添加小浣熊账号时不会发起任何上游请求**。
   - 一旦管理员添加并启用小浣熊账号，桌面客户端请求头模拟以及登录/续期/签到路径中的设备绑定与心跳即**默认生效**（当前版本未提供单独关闭桌面头模拟或设备绑定的配置项）。
   - 如不接受上述客户端模拟与可信设备绑定带来的账号风险，请勿添加商汤小浣熊账号，或在面板「账号池」中禁用/删除对应账号。

## 每日积分领取与面板内人机验证（2026-12 上游改版）

上游自 `2026-12` 起将每日 300 积分由自动入账调整为「显式手动领取 + 阿里云 Captcha V2 人机验证」：

1. **状态识别与后台优雅退避**：
   - [`quota.go`](../backend/internal/raccoon/quota.go) 的 `DailyStatus` 与 `ClaimDaily` 优先读取 `GET /api/web/office/v3/setting_info` 的 `data.daily_point_claim` 字段（若未返回该字段则兼容回落至旧的 `daily_grant` 流水判定）。
   - 当 `status="claimed"` 时直接确认今日已领取；当 `status="claimable"` 时，后台自动签到**不会向 `/api/web/points/v2/daily-claim` 发起必败的无验证请求**，仅执行安全心跳并把 `next_claim_at` 推迟至次日北京时间 `00:10`，避免高频空轮询触发风控。
   - 设备绑定仅在 `user_info.trusted_device` 明确处于未绑定且无需重登（`!bound && !needs_relogin`）时触发，避免对异常会话重复绑定。
2. **面板内人工验证领取（非自动化绕过）**：
   - 账号池对支持交互验证的未领账号显示「验证领取」入口，点击后打开同源独立弹窗页 `GET /admin/claim-verify`（受 `withAdminAuth` 管理员会话保护）。
   - 后端通过 `POST /admin/api/claim/interactive/prepare`（调用上游 `POST /api/web/points/v2/daily-claim/prepare`）下发 `claim_token` 与阿里云 V2 参数，由管理员在自己的本地浏览器中亲自完成无痕/滑块验证，再通过 `POST /admin/api/claim/interactive/submit` 提交上游 `POST /api/web/points/v2/daily-claim`。遇业务码 `1000201`/`1000202` 时由同一验证实例接管弹出滑块供用户完成；不保存账号密码，也不内置任何自动化过验证码脚本。
   - **CSP 隔离边界**：主控制台 `/` 与 `/assets/*` 的严格 `consoleCSP` 保持完全不变；仅独立弹窗页 `/admin/claim-verify` 声明面向阿里云 Captcha V2 的隔离 CSP，且禁止被第三方页面嵌套（`frame-ancestors 'none'`）。
