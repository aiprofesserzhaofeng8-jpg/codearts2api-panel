# 网关模型五档实测 · 2026-11-27

[逐模型 CSV](REASONING-LEVELS-ALL-2026-11-27.csv) 共 262 行，覆盖 22 个聊天平台的 156 个来源候选，以及 106 个单列的公开名称。TypeSafe 为决策接口，没有聊天档位。

使用当前网关密钥请求 Chat Completions，五档为 low、medium、high、xhigh、max。每格保留 HTTP 结果。完整通过要求回答 391 且正常结束。三档列可直接筛出 low、high、max 均完整通过的行。按用户确认的分类口径，合法五档全部成功即归入正常五档组；low/high/max 成功且另外两档被拒绝的归入正常三档组。非法值的结果保留在独立列，不作为正常组准入条件。这里的正常表示请求兼容性通过。

来源清单取自已保存的原始来源目录、仓库配置、验收记录以及本次实际目录查询。共享名称按请求时的网关路由测试。来源行中含已下架、当前无权访问以及仅供探测的 ID。公共目录只列当前密钥可见条目，缺少管理员侧完整目录快照。

六个来源复用同日完整五档及负对照。遇到权限、配额、模型不存在或上游限流时，其余格标明未测。503、502、超时及输出截断均保留为未决。同平台串行复测并发阶段的 503，并提高截断样本的输出预算。复测取得完整成功时采用成功结果，原始尝试记录保留在本地。

| 平台 | 条目 | 五档均完整答对 | low/high/max 均完整答对（含五档） | 非法值也返回 200 |
|---|---:|---:|---:|---:|
| antigravity | 1 | 0 | 0 | 0 |
| bedrock | 1 | 0 | 0 | 0 |
| chatgpt | 12 | 0 | 0 | 0 |
| claude | 1 | 0 | 0 | 0 |
| cline | 1 | 0 | 0 | 0 |
| codearts | 15 | 10 | 12 | 5 |
| commandcode | 1 | 0 | 0 | 0 |
| deepseek | 1 | 0 | 0 | 0 |
| gemini | 2 | 0 | 0 | 0 |
| grok | 1 | 0 | 0 | 0 |
| kimi | 1 | 0 | 0 | 0 |
| kiro | 8 | 0 | 0 | 0 |
| minimax | 1 | 0 | 0 | 0 |
| mobileclaw | 3 | 1 | 3 | 0 |
| officeace | 1 | 0 | 0 | 0 |
| opencode | 1 | 0 | 0 | 0 |
| qoder | 15 | 0 | 0 | 0 |
| teleagent | 5 | 4 | 5 | 0 |
| trae | 54 | 14 | 14 | 5 |
| vertex | 1 | 0 | 0 | 0 |
| workbuddy | 29 | 18 | 18 | 15 |
| zhipu | 1 | 0 | 0 | 0 |
| 共享路由 | 106 | 27 | 29 | 16 |
| TypeSafe | 0 | — | — | — |

逐格诊断及历史对照见 CSV。
## 四档疑似样本复测

2026-11-27 19:28（北京时间），串行补测 Trae cn/Doubao-Seed-2.1-Pro 的 low、cn/glm-5 的 max，以及各自的非法字符串。四次均 HTTP 200、答案 391、finish_reason=stop。结合此前另外四档的成功记录，两来源均已有五档请求成功证据，未发现只接受四档的限制；非法值也成功，控制效果仍未确认。原始记录为本地 artifacts/reasoning-all/four-level-retest.jsonl。CSV 与平台汇总已同步。

## Trae 11 个部分成功来源的串行复测

2026-11-27 20:10–20:12（北京时间），逐来源串行重新请求 low、medium、high、xhigh、max，输出预算 1536 token。55 次请求全部 HTTP 200、答案 391、finish_reason=stop。按已确认的合法档位请求兼容口径，11 个来源全部归入正常五档组：

- `trae/cn/DeepSeek-V4-Flash`
- `trae/cn/DeepSeek-V4-Flash-Official`
- `trae/cn/DeepSeek-V4-Pro`
- `trae/cn/DeepSeek-V4-Pro-Official`
- `trae/cn/Doubao-Seed-2.0-Code`
- `trae/cn/Doubao-Seed-2.1-Turbo`
- `trae/cn/glm-5-turbo`
- `trae/cn/glm-5.2`
- `trae/cn/glm-5.3-flash`
- `trae/cn/glm-5.3-flashx`
- `trae/cn/kimi-k2.6`

本轮未测试非法值或 off，未改变模型策略和运行部署。脱敏逐次记录：本地 artifacts/reasoning-all/trae-eleven-retest.jsonl。原始来源的正常组总数更新为 52（五档 47、三档 5）。共享名称没有在本轮重测，其结果保留此前证据。
