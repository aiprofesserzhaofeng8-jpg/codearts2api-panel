# Issue #1 · CodeArts 单来源统一模型

在 v0.5.6（`ff14e51`）上复核了[提报者的 v0.4.21 Docker 场景](https://github.com/aiprofesserzhaofeng8-jpg/codearts2api-panel/issues/1)。分组为 `qualified_only`，统一名称 `deepseek-v4.1-flash` 只挂 `codearts/deepseek-v4.1-flash`。该精确来源的工具能力已有[两轮实测](CODEARTS-FLASH-TOOLS-2026-11-19.md)。

## 请求结果

[TestIssue1QualifiedOnlyCodeArtsCapabilityErrors](../../backend/internal/server/unified_api_test.go) 使用隔离 Store、分组密钥和假 CodeArts 传输，从 `POST /v1/chat/completions` 发起非流式请求。第一行使用当前默认来源声明，后三行分别注入单个目录条件以验证拒绝原因。

|目录条件|请求|HTTP|客户端消息|假上游调用|
|---|---|---:|---|---:|
|目录缺少工具标志，精确来源有已验收的工具声明|客户端工具，max_tokens=16|200|正常完成|1|
|来源明确不支持工具|同一工具请求|400|当前分组可用来源：所有候选来源均不支持客户端工具|0|
|来源明确不支持图片|图片消息|400|当前分组可用来源：所有候选来源均不支持图片|0|
|来源最大输出为 4,096|请求 4,097 个输出 token|400|当前分组可用来源：请求的最大输出 4097 token 超过各候选来源的上限|0|

三个 400 均返回 `model_capability_unavailable`。分组模式决定裸名称如何解析，来源筛选检查同一候选能否承接整条请求。声明缺失时，部分聊天来源仍可按适配器规则转发图片或流式函数工具。[路由实现](../../backend/internal/catalog/unified_routing.go)

## 精确来源的静态声明

覆盖[默认目录](../../backend/internal/catalog/default_models.json)中有能力记录的全部 14 个 CodeArts 来源，包含[离线兜底目录](../../backend/internal/registry/registry.go)的全部 8 项。表中“未声明”表示精确来源记录没有该值。运行时清单的 `SupportsImages` 为真时，`FromBuiltin` 会额外登记图片支持。原生型号约束在能力筛选时另外生效，例如 GLM-5.2 和 GLM-5.3 的原生规格限制图片输入。

|CodeArts 来源（省略 codearts/）|图片|客户端工具|来源最大输出 token|
|---|---|---|---|
|`deepseek-v4.1-flash`|未声明|支持|未声明|
|`deepseek-v4.1-flash-1017`|支持|支持|未声明|
|`GLM-5.2`|未声明|支持|未声明|
|`glm-5.2-sft-harmony`|未声明|支持|未声明|
|`glm-5.3`|未声明|支持|未声明|
|`glm-5.3-flash`|未声明|支持|未声明|
|`kimi-k2.6-vl`|未声明|支持|未声明|
|`kimi-k3`|支持|支持|未声明|
|`kimi-k3.1-pro`|未声明|支持|未声明|
|`openpangu-2.0-flash`|未声明|支持|未声明|
|`openpangu-2.0-pro`|未声明|支持|未声明|
|`openpangu-2.1-pro`|未声明|支持|未声明|
|`Qwen3-VL-235B`|未声明|支持|未声明|
|`speed`|支持|支持|未声明|

`glm-5.3-flash` 的 4,096 是客户端推荐输出，128K 是底模规格。该 CodeArts 来源的输出上限仍缺实测或平台声明。Qwen3-VL-235B 和 kimi-k2.6-vl 在历史清单列为“图片理解”，后续精确来源复测遇到 404，现有记录不足以增加图片闭环声明。本次保留现有目录值。[历史清单](../UPSTREAM-README.md) · [精确来源复核](SOURCE-CAPABILITIES-R2-2026-11-07.md) · [工具验收](CODEARTS-TRAE-TOOLS-2026-11-19.md)

管理员在“模型 → 统一模型 → 编辑 → 原始来源”查看图片、工具状态及选择来源。两项状态由目录和已验收记录提供。客户端推荐输出可在“模型 → 客户端兼容与压缩策略”设置。这次覆盖当前代码的本地请求路径，历史 Docker 实例、真实上游以及提报者怀疑的目录刷新时序均未重放。
