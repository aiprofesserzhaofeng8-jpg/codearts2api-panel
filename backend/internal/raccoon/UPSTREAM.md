# SenseTime Raccoon (商汤小浣熊 / xiaohuanxiong.com) protocol

`backend/internal/raccoon` implements the SenseTime Raccoon (`xiaohuanxiong.com`, provider ID `raccoon`) upstream channel.

Protocol references and verified endpoints (based on MIT-licensed `rsfree/xhx2api` and `bluechonk/modelmux` protocol documentation):
- `GET  https://xiaohuanxiong.com/code/authorize?login_source=desktop&appname=办公小浣熊客户端&state=<64hex>`
- `POST https://xiaohuanxiong.com/api/web/auth/v1/login_with_authorization_code` (exchanges `office-raccoon://auth/callback?code=...&state=...`)
- `POST https://xiaohuanxiong.com/api/web/auth/v1/refresh` (with `/api/electron/auth/v1/refresh` fallback; rotating `refresh_token`)
- `GET  https://xiaohuanxiong.com/api/web/auth/v1/user_info` (user profile, phone number, `trusted_device.bound`)
- `POST https://xiaohuanxiong.com/api/web/auth/v1/devices_current_bind` (trusted device binding required for daily points)
- `POST https://xiaohuanxiong.com/api/web/auth/v1/devices_current_heartbeat` (trusted device keepalive)
- `GET  https://xiaohuanxiong.com/api/web/llm/v2/model_catalog` (dynamic catalog incl. `visible=false` models, multipliers, limited-free tags, `params.raccoon_thinking`)
- `POST https://xiaohuanxiong.com/api/web/llm/v2/chat/completions` (OpenAI-compatible SSE chat completions with desktop identity headers and `raccoon_thinking_level`)
- `GET  https://xiaohuanxiong.com/api/web/points/v1/balance` (with `/api/web/office/v3/setting_info` fallback on 403)
- `GET  https://xiaohuanxiong.com/api/web/points/v2/bills?type=income` (with `/api/web/points/v1/bills` fallback)
- `POST https://xiaohuanxiong.com/api/web/desktop/v1/login/points/grant` & `POST https://xiaohuanxiong.com/api/web/mobile/v1/login/points/grant` (idempotent one-time onboarding grants)

No proprietary client binaries or third-party private secrets are bundled.
