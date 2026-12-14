# SenseTime Raccoon (商汤小浣熊 / xiaohuanxiong.com) protocol

`backend/internal/raccoon` implements the SenseTime Raccoon (`xiaohuanxiong.com`, provider ID `raccoon`) upstream channel against this project's `provider` interface (standard library and project internal packages only).

## Third-party protocol references and licenses

- [rsfree/xhx2api](https://github.com/rsfree/xhx2api/tree/6a34766db277ed2b3e17c39dc15253b8f81d093b) (MIT License, pinned commit `6a34766db277ed2b3e17c39dc15253b8f81d093b`):
  - Referenced HTTP endpoints, desktop headers, device bind/heartbeat payloads, catalog/points fields, and error codes (`internal/upstream/authapi.go`, `client.go`, `device.go`, `models.go`).
  - Adapted error-signal classification patterns (`isParamError`, `isQuotaExhausted`, `isSessionDead` in `chat.go`) to this project's `provider.Error` model.
  - Did not copy its account pool, proxy manager, or static model fallback tables.
- [bluechonk/modelmux](https://github.com/bluechonk/modelmux/tree/702eb6a599fabc846d3874a4d67bf5e31c6c34e7) (MIT License, pinned commit `702eb6a599fabc846d3874a4d67bf5e31c6c34e7`):
  - Referenced protocol documentation only (`docs/channels/raccoon/PROTOCOL.md`) for endpoint shapes, desktop client identity constants (`Raccoon Work/1.1.5 (Windows)` / `v1.1.5` / `desktop-windows-x64`), and billing/daily check-in semantics.
  - No source code from `bluechonk/modelmux` was copied.

The full MIT license texts and copyright notices for both `rsfree/xhx2api` and `bluechonk/modelmux` are retained in [licenses/THIRD-PARTY-MIT.txt](../../../licenses/THIRD-PARTY-MIT.txt) and recorded in [NOTICE](../../../NOTICE), which are distributed alongside release archives.

## Referenced endpoints

- `GET  https://xiaohuanxiong.com/code/authorize?login_source=desktop&appname=办公小浣熊客户端&state=<64hex>`
- `POST https://xiaohuanxiong.com/api/web/auth/v1/login_with_authorization_code` (exchanges `office-raccoon://auth/callback?code=...&state=...`)
- `POST https://xiaohuanxiong.com/api/web/auth/v1/refresh` (with `/api/electron/auth/v1/refresh` fallback; rotating `refresh_token`)
- `GET  https://xiaohuanxiong.com/api/web/auth/v1/user_info` (user profile, phone number, `trusted_device.bound`)
- `POST https://xiaohuanxiong.com/api/web/auth/v1/devices_current_bind` (trusted device binding required for daily points)
- `POST https://xiaohuanxiong.com/api/web/auth/v1/devices_current_heartbeat` (trusted device keepalive)
- `GET  https://xiaohuanxiong.com/api/web/llm/v2/model_catalog` (dynamic catalog incl. `visible=false` models, multipliers, limited-free tags, `params.raccoon_thinking`)
- `POST https://xiaohuanxiong.com/api/web/llm/v2/chat/completions` (OpenAI-compatible SSE chat completions with desktop identity headers and declared `raccoon_thinking_level`)
- `GET  https://xiaohuanxiong.com/api/web/points/v1/balance` (with `/api/web/office/v3/setting_info` fallback on 403)
- `GET  https://xiaohuanxiong.com/api/web/points/v2/bills?type=income` (with `/api/web/points/v1/bills` fallback)
- `POST https://xiaohuanxiong.com/api/web/desktop/v1/login/points/grant` & `POST https://xiaohuanxiong.com/api/web/mobile/v1/login/points/grant` (idempotent one-time onboarding grants)

## Implementation boundaries

- Catalog parsing adopts only fields explicitly returned by `/model_catalog`: missing `context` / `max_output` stay `0` (unknown), empty catalogs return an upstream error instead of static fallback models, and `image_input` / `tool_calling` are never inferred from model names or `tags`.
- Thinking levels follow the project's declarative model (`provider.Model.Reasoning` with `upstream_declared` from `params.raccoon_thinking`, merged with `admin_declared` via `catalog.SourceReasoning`). Undeclared or out-of-list `reasoning_effort` values return HTTP 400 without upstream calls or heuristic mapping.
- Error messages returned to clients use fixed text plus business code only; raw upstream response bodies are never concatenated into client-facing errors, and content moderation is not inferred from free-text substrings.
- Desktop header emulation and trusted device bind/heartbeat behavior and account risks are documented in [docs/RACCOON.md](../../../docs/RACCOON.md).
- No proprietary client binaries or third-party private secrets are bundled.

## Desktop loopback return (2026-12-14)

The public [authorization page](https://xiaohuanxiong.com/authorize) recognizes
`desktop_callback=loopback` and a `redirect` of
`http://127.0.0.1:<port>/auth/callback` for a 64-character lowercase hex state.
This is observed web behavior. The original desktop and manual callback paths remain available.
No client code was copied. Local browser verification used a simulated provider.

## Daily verification (2026-12-14)

Adapted the `daily_point_claim` status and point parsing, next Beijing 00:10 window, and heartbeat-aware test fixture from [ZOO98's PR #24](https://github.com/aiprofesserzhaofeng8-jpg/codearts2api-panel/pull/24), commit `85796d2`. The adapter reads `GET /api/web/office/v3/setting_info`. Only a reported `claimed` status confirms the new flow. Unknown points stay unknown. A missing field in a successful response selects the existing legacy flow.

## Interactive daily claim (2026-12-14)

Adapted the prepare and submit protocol, public scene configuration and business codes from ZOO98's PR #24 at `85796d2`. See [Alibaba Cloud CAPTCHA V2 integration](https://help.aliyun.com/zh/captcha/web-and-h5-client-v2-architecture-access). No SDK is bundled.

The adapter calls `POST /api/web/points/v2/daily-claim/prepare` and `POST /api/web/points/v2/daily-claim` only for explicit interactive operations. No binding or onboarding request is added. Success requires an explicit claimed result or the already-claimed response. The panel keeps the ticket server-side, isolates the widget in an opaque sandbox and never automatically replays submissions. The official app remains an alternative.
