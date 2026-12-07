# 商汤小浣熊（SenseTime Raccoon）接入说明

独立的 `raccoon` 适配器支持商汤小浣熊（`xiaohuanxiong.com`）原生反代，支持浏览器授权回调登录、凭据 JSON 导入、自动续期、可信设备绑定与心跳、动态模型目录、积分/每日池查询及每日签到（含桌面端与移动端首登奖励补领）。

## 接入方式

1. **浏览器授权登录**：面板生成 `xiaohuanxiong.com/code/authorize` 链接，在浏览器完成授权后将 `office-raccoon://auth/callback?code=...&state=...` 完整地址粘贴回面板完成单次换码。
2. **凭据 JSON 导入**：支持导入包含 `access_token` / `refresh_token`（兼容 `access` / `refresh` 字段名）的 JSON 凭据。

## 协议与防风控细节

- 上游推理：`POST https://xiaohuanxiong.com/api/web/llm/v2/chat/completions`（通过网关统一兼容 Chat Completions、Responses、Anthropic Messages）。
- 原始模型调用名为 `raccoon/cn/<模型ID>`，同时兼容 `raccoon/<模型ID>` 简写。
- 思考强度：根据目录接口的 `params.raccoon_thinking` 将 `reasoning_effort` 向上对齐为 `raccoon_thinking_level`（`level_1`–`level_5`），并剥离易触发上游报错的 `temperature` 字段。
- 风控冷却：命中 `200109` 临时限制时写入 3 小时 `RetryAt` 静默冷却；命中 `200103` 并发限流时短退避不罚号。
- 协议参考：MIT 开源项目 `rsfree/xhx2api` 与 `bluechonk/modelmux`。
