# 混合工作区文件归属

以 `f452bc3` 为基线。下表覆盖 129 个跟踪差异和新增文件。表中“部分”表示仅提取指明的 hunk。

| 文件 | 批次 | 去向和依据 |
|---|---|---|
| `api/admin.openapi.yaml` | 2 | 已纳入。 "/admin/api/logs/health": { "get": { "operationId": "getPassiveHealth", "responses": { "200" |
| `backend/internal/apierr/apierr.go` | 1/6/其他 | 部分或修订。提取 503 映射，排除另一个模型错误类型调整。 From |
| `backend/internal/bedrock/client.go` | 6 | 已纳入。 request, bedrockHTTPError |
| `backend/internal/catalog/client_metadata.go` | 其他 | 未纳入。 recommendClientPolicy |
| `backend/internal/catalog/client_references_test.go` | Kiro/其他 | 未纳入。 TestBundledReferenceOfflineAndPrecedence, TestKiroPublicReferenceRespectsRegionalOutputLimit |
| `backend/internal/catalog/default_models.json` | Kiro/其他 | 未纳入。 "id": "kiro/us-east-1/claude-opus-4.6", "verified_at": "2026-12-04", "reference": "docs/acce |
| `backend/internal/catalog/native_models.go` | 其他 | 未纳入。 constrainNative |
| `backend/internal/catalog/native_models_test.go` | 其他 | 未纳入。 TestNativeVisionRequiresSourceSupport, TestUnifiedVerifiedServiceVisionAndBudget |
| `backend/internal/catalog/routing.go` | 其他 | 未纳入。 PublicModel |
| `backend/internal/catalog/source_capabilities.go` | 其他 | 未纳入。 exactSourceEvidence, reviewedSourceCapabilities |
| `backend/internal/catalog/unified_projection.go` | 其他 | 未纳入。 ClientModels, Profile, routedClientBudget |
| `backend/internal/catalog/unified_routing.go` | 其他 | 未纳入。 FilterRequirements, mayForwardImage, forwardsClientFunctions |
| `backend/internal/chatgpt/client.go` | 其他 | 未纳入。 Stream |
| `backend/internal/chatgpt/native.go` | 其他 | 未纳入。 StreamNative |
| `backend/internal/chatwire/chat.go` | 其他 | 未纳入。 Decode, DecodeWithError |
| `backend/internal/cline/stream.go` | 6 | 已纳入。 Stream |
| `backend/internal/codearts/client.go` | 6/其他 | 部分或修订。只取等待期限，流解析留在原工作区。 FetchBuiltinModels, ChatStream, Chat, chatRetryDeadline |
| `backend/internal/config/unified_models.go` | 1 | 已纳入。 NonRetryableRequest |
| `backend/internal/gateway/completions.go` | 其他 | 未纳入。 collectStream, Stream, observeUndelivered |
| `backend/internal/gateway/summary.go` | 其他 | 未纳入。 RunSummary |
| `backend/internal/googlewire/response.go` | 其他 | 未纳入。 Decode |
| `backend/internal/kiro/UPSTREAM.md` | Kiro | 未纳入。 - 上下文统计帧之后继续读取到流结束。只有统计且在完整帧边界结束时交付空回合。无帧响应、半帧、损坏的推理内容和未完成工具各自沿用错误处理。 |
| `backend/internal/kiro/chat.go` | Kiro | 未纳入。 chatBody, Stream |
| `backend/internal/kiro/client_test.go` | Kiro | 未纳入。 TestBinaryStreamPreservesToolsRefusalUsageAndRejectsDamage |
| `backend/internal/kiro/eventstream.go` | Kiro | 未纳入。 readFrame, tokenValue, convertStream, brokenStream |
| `backend/internal/kiro/response.go` | Kiro | 未纳入。 convertResponse |
| `backend/internal/kiro/response_test.go` | Kiro | 未纳入。 TestResponseErrorsRemainFailuresAndPrivate, TestResponseStreamsBeforeEOFAndPropagatesCancell |
| `backend/internal/kiro/stream_recovery_test.go` | Kiro | 未纳入。 TestEmptyFramesDoNotCommitAndDamagedReasoningFails |
| `backend/internal/messagewire/messages.go` | 其他 | 未纳入。 Decode |
| `backend/internal/mobileclaw/chat.go` | 其他 | 未纳入。 Stream |
| `backend/internal/officeace/chat.go` | 6/其他 | 部分或修订。只取等待期限，流解析留在原工作区。 quirksFor, Stream, classifyError |
| `backend/internal/officeace/client_test.go` | 6 | 已纳入。 TestTokenRatesWrapperAndBonusCurrentValue, TestStreamRetryDeadline |
| `backend/internal/protocol/aggregate.go` | 其他 | 未纳入。 AggregateSSE |
| `backend/internal/protocol/anthropic.go` | 其他 | 未纳入。 FromOpenAI |
| `backend/internal/protocol/requirements.go` | 其他 | 未纳入。 InspectRequirements |
| `backend/internal/protocol/requirements_test.go` | 其他 | 未纳入。 TestNativeCapabilityInspection, TestStreamingClientFunctions |
| `backend/internal/provider/provider.go` | 其他 | 未纳入。 ImagePassthrough bool   json:"-" // Client may submit images for an upstream decision. Image |
| `backend/internal/providerhttp/client.go` | 1/6 | 已纳入。 FailureResponse, WithRetryDeadline, RetryAt |
| `backend/internal/providerhttp/native.go` | 其他 | 未纳入。 NativeSSE |
| `backend/internal/providerhttp/retry_after_test.go` | 1 | 已纳入。 TestFailureResponseRetryAfter, TestRetryAtBoundaries |
| `backend/internal/qoder/chat.go` | 其他 | 未纳入。 normalizeEmptyToolContent, Stream |
| `backend/internal/responsescompat/chatcompletions_responses_bridge.go` | 桥接 | 部分或修订。 ChatCompletionsResponseToResponses, NewChatCompletionsToResponsesStreamState, ChatCompletion |
| `backend/internal/responsewire/responses.go` | 其他 | 未纳入。 Encode, Decode |
| `backend/internal/server/account_retry.go` | 1/6/Kiro | 部分或修订。保留换号期限，排除空回复重试。 withAccountRetry, Unwrap, Canceled, Failed |
| `backend/internal/server/anthropic.go` | 1/2/其他 | 部分或修订。排除 stop_reason 分类调整。 blockingAnthropic, streamAnthropic |
| `backend/internal/server/chat.go` | 1/2/其他 | 部分或修订。 blockingChat, streamChat, rewriteModel |
| `backend/internal/server/client_profile.go` | 其他 | 未纳入。 addImageCapability |
| `backend/internal/server/kiro_response_test.go` | Kiro | 未纳入。 TestKiroJSONLabelledStreamThroughGateway, TestKiroTerminalThroughGateway, TestKiroUsageRecei |
| `backend/internal/server/providers.go` | 1/Kiro/其他 | 部分或修订。恢复 WorkBuddy 专属短冷却，排除 Kiro 判定。 providerAccountError |
| `backend/internal/server/responses.go` | 1/2/其他 | 部分或修订。排除预缓冲起始帧。 handleResponses |
| `backend/internal/server/responses_test.go` | 其他 | 未纳入。 TestResponsesFailedStreamIsNotCompletedOrReplayed |
| `backend/internal/server/server.go` | 1/2/6 | 已纳入。 Handler, withAuthStyle, writeAPIErr |
| `backend/internal/server/source_status_test.go` | 1 | 已纳入。 TestChatGPT429CarriesRetryTimeIntoModelHealth |
| `backend/internal/server/users.go` | 2 | 已纳入。 type inferenceGroupKey struct{} |
| `backend/internal/server/workbuddy_recovery.go` | 1 | 已纳入。 canRecoverWorkBuddy |
| `backend/internal/server/workbuddy_recovery_test.go` | 其他 | 未纳入。排除把其他平台 502 冷却固定为 5 秒的断言。 TestWorkBuddyRecoveryLeavesOtherErrorCooldownsUnchanged |
| `backend/internal/storage/files.go` | 3 | 已纳入。 Save, writeHistorySnapshot, writeStateFile, writeState |
| `backend/internal/storage/model_health.go` | 1 | 已纳入。 MarkModelRateLimited, MarkModelStreamCooldown, MarkModelFailure, markModelResult, MarkModelR |
| `backend/internal/storage/pool.go` | 1 | 已纳入。 acquireReasoningAccount |
| `backend/internal/storage/store.go` | 2 | 已纳入。 AuthenticateKey, AuthenticateKeyIdentity, AuthenticateKeyForRequest |
| `backend/internal/storage/unified_admission_test.go` | 1 | 已纳入。 TestUnifiedAtomicNeverAddsNewGrantCandidates, TestUnifiedSourceRetryTimeAndRecovery |
| `backend/internal/teleagent/chat.go` | 6/其他 | 部分或修订。只取等待期限，流解析留在原工作区。 Stream |
| `backend/internal/trae/chat.go` | 6 | 已纳入。 Stream |
| `backend/internal/upstream/codearts/adapter.go` | 其他 | 未纳入。 Chat |
| `backend/internal/usage/types.go` | 2 | 已纳入。 GroupID         string           json:"group_id,omitempty" ClientRejected  bool              |
| `backend/internal/workbuddy/client.go` | 1/其他 | 部分或修订。只取等待期限，流解析留在原工作区。 conversationHeaders, upstreamErrorAt, upstreamError, doJSON, Refresh, Stream |
| `docs/KIRO.md` | Kiro | 未纳入。 - 历史助手消息的独立 reasoning_content 不发送给此原生端点。该端点没有对应历史字段，把它拼成 <thinking> 正文会导致某些工具续答空结束。可见正文、工具调用 |
| `docs/architecture/GATEWAY-CAPABILITIES.md` | 其他 | 未纳入。 统一模型按授权来源、适配器和原生规格筛选。图片能力允许使用经精确来源实测的增强服务。原生支持图片，不代表每个来源均可传图；平台某入口实测能识图，也不能证明同名底模原生支持图片。能力计算 |
| `frontend/src/api/client.ts` | 2 | 已纳入。 const scoped = /^\/(?:admin\/api\/(usage／logs(?:\/health)?／audit／pricing／model-policies／user |
| `frontend/src/api/generated/admin.ts` | 2 | 已纳入。 "/admin/api/logs/health": { parameters: { query?: never; header?: never; path?: never; cooki |
| `frontend/src/components/SearchableSelect.vue` | 其他 | 未纳入。 available.value = Array.from(control().options) .filter(option => !option.hidden) .map(optio |
| `frontend/src/components/UiIcon.vue` | 其他 | 未纳入。 defineProps<{ name: 'refresh' ／ 'chevron-down' ／ 'arrow-right' ／ 'download' ／ 'check' ／ 'ext |
| `frontend/src/components/native-select-menu.ts` | 其他 | 未纳入。 installSelectMenus |
| `frontend/src/features/keys/controller.js` | 其他 | 未纳入。 renderKeys |
| `frontend/src/features/logs/LogsPage.vue` | 2 | 已纳入。 import PassiveHealth from './PassiveHealth.vue'; <section id="tab-logs" role="tabpanel" aria |
| `frontend/src/features/logs/controller.js` | 2 | 已纳入。 renderLogs |
| `frontend/src/features/settings/VersionBadge.vue` | 其他 | 未纳入。 const ready = computed(() => ['ready', 'restarting'].includes(v.maintenance.phase)); const p |
| `frontend/src/features/settings/version.ts` | 其他 | 未纳入。 mountVersion |
| `frontend/src/features/users/ConsumerPlans.vue` | 其他 | 未纳入。 <div class="table-wrap"><table><thead><tr><th>{{tr('套餐')}}</th><th>{{tr('分组')}}</th><th>{{tr |
| `frontend/src/i18n/locales/en.json` | 2/其他 | 部分或修订。仅纳入健康指标。 "最新版本": "Latest version", "有新版本可用！": "New version available!", "立即更新": "Update now", "更新完成": |
| `frontend/src/styles/console.css` | 其他 | 未纳入。 .external-select-popup.row-actions-popup { width:max-content; min-width:min(8rem, calc(100%  |
| `scripts/connect-client.py` | 其他 | 未纳入。 PI_MODELS_EXTENSION = '// Pi owns credential resolution, cancellation and the model registry |
| `scripts/groups-smoke.cjs` | 其他 | 未纳入。 const openKeyGroupMenu = async () => { const trigger = keyRow().getByRole('combobox',{name:' |
| `scripts/pi/codearts-models.ts` | 其他 | 未纳入。 const preferred = old?.maxTokens ?? profile.max_output_tokens; const limit = row.codearts?.m |
| `scripts/web-maintenance-smoke.cjs` | 其他 | 未纳入。 await section.getByText('有新版本可用！').waitFor(); assert.equal(await section.getByRole('button', |
| `backend/internal/app/passive_health_ui_test.go` | 2 | 已纳入。 TestPassiveHealthBrowser |
| `backend/internal/catalog/client_tool_routing_test.go` | 其他 | 未纳入。 TestNewModelClientToolRouting, TestStreamingToolRequestNeedsOneEligibleSource, TestNewModelI |
| `backend/internal/chatgpt/reply.go` | 其他 | 未纳入。 readReply, readOtherReply, replyFormatError |
| `backend/internal/chatwire/stream.go` | 其他 | 未纳入。 NewStream, Chunk, hasContent, complete, onlyEmptyChoice, EndFailure, End, Unwrap, Undelivere |
| `backend/internal/chatwire/stream_test.go` | 其他 | 未纳入。 TestStreamChoiceAndToolBoundaries |
| `backend/internal/kiro/event_variants_test.go` | Kiro | 未纳入。 TestKiroEventVariants, TestKiroToolFragmentOwnership, TestKiroContextSignal |
| `backend/internal/kiro/request_turns.go` | Kiro | 未纳入。 forWire, encodeTurns |
| `backend/internal/kiro/request_turns_test.go` | Kiro | 未纳入。 TestImageOnlyTurnKeepsWireShapeInHistory, TestHistoricalReasoningDoesNotBecomeAssistantText |
| `backend/internal/kiro/stream_metadata.go` | Kiro | 未纳入。 count, logFailure, isFollowup, metadataFinish, tokenReceipt |
| `backend/internal/kiro/stream_turn.go` | Kiro | 未纳入。 conclude |
| `backend/internal/provider/empty_completion.go` | 其他 | 未纳入。 Error, UndeliveredFrames |
| `backend/internal/providerhttp/responses_error.go` | 其他 | 未纳入。 ResponsesFailure, InvalidResponseEvent, ResponsesRetryHint |
| `backend/internal/responsescompat/incomplete_tool_test.go` | 桥接 | 部分或修订。 TestTruncatedToolRemainsIncomplete, TestTerminalOutputMatchesAnnouncedIndices |
| `backend/internal/responsewire/parts.go` | 其他 | 未纳入。 newTextReplay, eventIndex, bind, write, snapshot |
| `backend/internal/responsewire/parts_test.go` | 其他 | 未纳入。 TestReconcileMixedSnapshot |
| `backend/internal/server/adapter_deadline_test.go` | 6 | 已纳入。 TestAdapterDeadlineHTTP, TestCodeArtsChatDeadlineHTTP, TestClassifiedDeadlineRecoveryHTTP |
| `backend/internal/server/chatgpt_reply_test.go` | 其他 | 未纳入。 TestChatGPTReplyClassification |
| `backend/internal/server/health_inventory_test.go` | 2 | 已纳入。 TestHealthSettlementInventory |
| `backend/internal/server/kiro_continuation_test.go` | Kiro | 未纳入。 TestKiroParallelToolContinuation, TestKiroContextOnlyEndsOnce |
| `backend/internal/server/new_model_tools_test.go` | 其他 | 未纳入。 TestPiNewModelClientFunctions, TestDiscoveredKiroImagePassthrough |
| `backend/internal/server/passive_health.go` | 2 | 已纳入。 handlePassiveHealth |
| `backend/internal/server/passive_health_test.go` | 2 | 已纳入。 TestPassiveHealthGroupPinnedDuringRequest, TestPassiveHealthAccess |
| `backend/internal/server/responses_failure_test.go` | 其他 | 未纳入。 responsesFailureServer, failureEvent, TestResponsesFailureDelivery, TestResponsesRateWindowS |
| `backend/internal/server/stream_semantics_test.go` | 其他 | 未纳入。 TestChatStreamSemanticCompletion, TestGatewayStreamSemanticCompletion, TestMalformedFirstToo |
| `backend/internal/server/workbuddy_clock_test.go` | 1 | 已纳入。 TestWorkBuddyClockHTTP |
| `backend/internal/server/workbuddy_retry_after_test.go` | 1 | 已纳入。 TestWorkBuddyExplicitDeadlineFailover, addWBBackup, TestWorkBuddyFinalDeadline, TestWorkBudd |
| `backend/internal/storage/history_load_test.go` | 3 | 已纳入。 historyFixture, TestHistoryLoad |
| `backend/internal/storage/model_deadline_test.go` | 1 | 已纳入。 TestModelDeadlineAtSchedulingBoundary |
| `backend/internal/usage/health.go` | 2 | 已纳入。 distribution, observe, PassiveHealth |
| `backend/internal/usage/health_test.go` | 2 | 已纳入。 TestPassiveHealthReferenceWindow |
| `backend/internal/workbuddy/retry_after_test.go` | 1 | 已纳入。 TestJSONBusinessRetryAfter |
| `docs/acceptance/HISTORY-STORAGE-BASELINE-2026-12-06.md` | 3 | 已纳入。 # 用量历史存储基线 |
| `docs/acceptance/KIRO-HISTORY-REASONING-2026-12-05.md` | Kiro | 未纳入。 # Kiro 历史推理导致工具续答空结束 |
| `docs/acceptance/KIRO-OPUS-TOOLS-VISION-2026-12-04.md` | Kiro | 未纳入。 # Kiro Opus 4.6 和 5.5 的工具与图片回传 |
| `docs/acceptance/KIRO-RESPONSE-COMPAT-2026-12-05.md` | Kiro | 未纳入。 # Kiro 响应与多轮工具回传验收 |
| `docs/acceptance/KIRO-TURN-REFACTOR-2026-12-05.md` | Kiro | 未纳入。 # Kiro 工具续答与空回复验收 |
| `docs/acceptance/WORKBUDDY-HEALTH-2026-12-06.md` | 1/2 | 部分或修订。 # WorkBuddy 冷却与管理员健康统计验收 |
| `docs/architecture/CLIENT-TOOLS-ROUTING-PLAN.md` | 其他 | 未纳入。 # 统一模型的客户端工具路由计划 |
| `docs/architecture/RESPONSES-FAILURE-PLAN.md` | 其他 | 未纳入。 # Responses 上游失败与限流恢复 |
| `docs/architecture/WORKBUDDY-RETRY-AND-HEALTH-PLAN.md` | 1/2 | 部分或修订。 # WorkBuddy 限流恢复、被动健康统计与后续路线 |
| `frontend/src/features/logs/PassiveHealth.vue` | 2 | 已纳入。 paginate |
| `scripts/check-health-schema17.py` | 2 | 已纳入。 TestWriteHealthFixture, TestReadHealthFixture |
| `scripts/check-workbuddy-clock.py` | 1 | 已纳入。 fixtureNow |
| `scripts/passive-health-smoke.cjs` | 2 | 已纳入。 // Run against TestPassiveHealthBrowser's isolated application and retained B1 data. |

未发现必须以“不明”纳入的文件。排除项中共用协议、目录和界面按独立功能归入“其他”，不推断其提交作者。

## 各实现提交的文件

### faf73df feat: 按上游期限恢复 WorkBuddy 调度并展示被动健康统计

- `api/admin.openapi.yaml`
- `backend/internal/apierr/apierr.go`
- `backend/internal/app/passive_health_ui_test.go`
- `backend/internal/config/unified_models.go`
- `backend/internal/providerhttp/client.go`
- `backend/internal/providerhttp/retry_after_test.go`
- `backend/internal/server/account_retry.go`
- `backend/internal/server/anthropic.go`
- `backend/internal/server/chat.go`
- `backend/internal/server/health_inventory_test.go`
- `backend/internal/server/passive_health.go`
- `backend/internal/server/passive_health_test.go`
- `backend/internal/server/providers.go`
- `backend/internal/server/responses.go`
- `backend/internal/server/server.go`
- `backend/internal/server/source_status_test.go`
- `backend/internal/server/users.go`
- `backend/internal/server/workbuddy_clock_test.go`
- `backend/internal/server/workbuddy_recovery.go`
- `backend/internal/server/workbuddy_retry_after_test.go`
- `backend/internal/storage/model_deadline_test.go`
- `backend/internal/storage/model_health.go`
- `backend/internal/storage/pool.go`
- `backend/internal/storage/store.go`
- `backend/internal/storage/unified_admission_test.go`
- `backend/internal/usage/health.go`
- `backend/internal/usage/health_test.go`
- `backend/internal/usage/types.go`
- `backend/internal/workbuddy/client.go`
- `backend/internal/workbuddy/retry_after_test.go`
- `docs/acceptance/WORKBUDDY-HEALTH-2026-12-06.md`
- `docs/architecture/WORKBUDDY-RETRY-AND-HEALTH-PLAN.md`
- `frontend/src/api/client.ts`
- `frontend/src/api/generated/admin.ts`
- `frontend/src/features/logs/LogsPage.vue`
- `frontend/src/features/logs/PassiveHealth.vue`
- `frontend/src/features/logs/controller.js`
- `frontend/src/i18n/locales/en.json`
- `scripts/check-health-schema17.py`
- `scripts/check-workbuddy-clock.py`
- `scripts/passive-health-smoke.cjs`

### 36e9033 perf: 缩短用量快照保存期间的准入锁等待

- `backend/internal/storage/files.go`
- `backend/internal/storage/history_load_test.go`
- `docs/acceptance/HISTORY-STORAGE-BASELINE-2026-12-06.md`

### 639cf8f fix: 六类适配器保留有效的上游重试期限

- `backend/internal/apierr/apierr.go`
- `backend/internal/bedrock/client.go`
- `backend/internal/cline/stream.go`
- `backend/internal/codearts/client.go`
- `backend/internal/officeace/chat.go`
- `backend/internal/officeace/client_test.go`
- `backend/internal/providerhttp/client.go`
- `backend/internal/server/account_retry.go`
- `backend/internal/server/adapter_deadline_test.go`
- `backend/internal/server/server.go`
- `backend/internal/teleagent/chat.go`
- `backend/internal/trae/chat.go`

### 06842fd fix: 按宣告顺序结束 Responses 工具项并保留截断状态

- `backend/internal/responsescompat/UPSTREAM.md`
- `backend/internal/responsescompat/chatcompletions_responses_bridge.go`
- `backend/internal/responsescompat/incomplete_tool_test.go`
- `backend/internal/responsescompat/upstream.json`

