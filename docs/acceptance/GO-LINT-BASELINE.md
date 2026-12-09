# Go lint 初始告警清单

位置基于 `ff14e51`，Go 1.27.3、golangci-lint v2.15.0、Linux/amd64，含测试。全量扫描 1,289 项。排除第三方来源后有 1,289 项，超过本批 40 处的处理上限。CI 从这个固定提交计算改动行。要重新查看完整存量，将 [.golangci.yml](../../backend/.golangci.yml) 复制到 backend 下一个临时文件，移除其中的 `new-from-rev`，用 `golangci-lint run --config <临时文件> ./...` 运行。

下表列出 backend 内文件及扫描时的行号，同一行可有多个诊断。govet 为零。

|文件|errcheck|staticcheck|ineffassign|
|---|---|---|---|
|`cmd/panel/bootstrap.go`|22, 35|—|—|
|`cmd/panel/main.go`|121, 129, 132, 144|—|—|
|`internal/access/authentication_test.go`|41, 55, 61, 74|—|—|
|`internal/access/identity_validation.go`|—|25|—|
|`internal/access/users.go`|—|75|—|
|`internal/accounts/provider_credentials_test.go`|65, 90, 96, 319|—|—|
|`internal/accounts/provider_logins_test.go`|466|—|—|
|`internal/accounts/renewal_integration_test.go`|37|—|—|
|`internal/antigravity/client_test.go`|30, 32, 40, 44, 82, 101, 116, 122, 124, 141, 145, 160, 166, 189|—|—|
|`internal/antigravity/native.go`|98|—|—|
|`internal/antigravity/native_test.go`|53, 60, 82, 88, 104, 123, 137, 179, 181, 183, 184|—|—|
|`internal/antigravity/oauth.go`|124|—|—|
|`internal/antigravity/onboard_save_test.go`|38, 40, 42, 45, 56|—|—|
|`internal/antigravity/onboard_test.go`|17, 19, 26, 31, 34, 69, 95, 117|—|—|
|`internal/antigravity/renewal_test.go`|25|—|—|
|`internal/app/access_management_test.go`|18, 32|—|—|
|`internal/app/account_management_test.go`|162, 166, 176|—|—|
|`internal/app/catalog_restore_http_test.go`|73, 79|—|—|
|`internal/app/configuration_test.go`|78, 95|—|—|
|`internal/app/credential_runtime_test.go`|—|43|—|
|`internal/app/runtime_http_test.go`|33, 66, 98, 112, 135|—|—|
|`internal/app/unified_live_test.go`|89, 523|—|—|
|`internal/awsquick/chat.go`|97|—|—|
|`internal/awsquick/client_test.go`|61, 115|—|—|
|`internal/awsquick/images.go`|33|—|—|
|`internal/awsquick/login.go`|41, 145, 153|100, 106, 113, 138|—|
|`internal/awsquick/media_test.go`|43, 45, 51, 57|34|—|
|`internal/bedrock/client.go`|113, 137, 147, 197|—|—|
|`internal/bedrock/login_save_test.go`|38|—|—|
|`internal/bedrock/wire_test.go`|102|—|—|
|`internal/catalog/partitions.go`|—|22|—|
|`internal/catalog/runtime_test.go`|210|—|—|
|`internal/chatgpt/alpha_search.go`|68|—|—|
|`internal/chatgpt/catalog_test.go`|21, 26|—|—|
|`internal/chatgpt/client.go`|336|—|—|
|`internal/chatgpt/client_test.go`|40|—|—|
|`internal/chatgpt/native.go`|40|—|—|
|`internal/chatgpt/quota_test.go`|57|—|—|
|`internal/chatwire/stream.go`|—|208|—|
|`internal/claude/client.go`|305|—|—|
|`internal/claude/client_test.go`|43, 49, 51|—|—|
|`internal/claude/native.go`|37|—|—|
|`internal/claude/quota_test.go`|53|—|—|
|`internal/cline/client_test.go`|34, 55, 76, 78, 82, 99, 122, 127, 147, 148, 162|—|—|
|`internal/cline/errors_test.go`|46, 49, 77|—|—|
|`internal/cline/login_save_test.go`|39|—|—|
|`internal/cline/stream.go`|26, 38|—|—|
|`internal/cnapi/client.go`|127|—|—|
|`internal/cnapi/client_test.go`|54, 58, 63, 101, 123, 171, 187, 222, 258, 278, 280|143|—|
|`internal/cnapi/coding_integration_test.go`|40, 43, 45, 81|—|—|
|`internal/cnapi/coding_plan_quota.go`|23|—|—|
|`internal/cnapi/coding_plan_quota_test.go`|11, 19, 26, 34, 41, 51, 58|—|—|
|`internal/cnapi/protocol.go`|85|—|—|
|`internal/cnapi/protocol_test.go`|41|—|—|
|`internal/codearts/client.go`|285, 313, 378|—|—|
|`internal/codearts/credit.go`|62|—|—|
|`internal/codearts/debug.go`|17, 20, 25, 30, 35, 46, 55|—|—|
|`internal/codearts/egress_test.go`|33, 44|—|—|
|`internal/codearts/login.go`|509, 689, 754|815|—|
|`internal/codearts/login_test.go`|139, 162, 168|—|—|
|`internal/codearts/login_ticket.go`|56|—|—|
|`internal/codearts/login_ticket_test.go`|112|—|—|
|`internal/codearts/manager.go`|—|85, 182|—|
|`internal/codearts/refresh.go`|142|257, 258, 260, 262|—|
|`internal/codearts/security_test.go`|32, 42|—|—|
|`internal/codearts/welfare.go`|141, 195, 269|—|—|
|`internal/commandcode/client_test.go`|37, 63, 65, 72, 100, 102, 107, 117, 128, 130, 142, 144, 152|—|—|
|`internal/commandcode/login_save_test.go`|35, 39, 47|—|—|
|`internal/commandcode/monthly_test.go`|25, 27, 38, 41, 47, 49, 51, 68|46|—|
|`internal/commandcode/stream.go`|73|—|—|
|`internal/commandcode/stream_test.go`|44, 67|—|—|
|`internal/config/prompt_management.go`|—|38|—|
|`internal/config/provider_settings.go`|—|49|—|
|`internal/egress/environment_test.go`|22, 33|—|—|
|`internal/egress/transport.go`|170|97|—|
|`internal/egress/transport_test.go`|69, 84, 89, 98, 102, 112, 122, 138, 155, 162, 163, 169, 170, 176, 177, 179, 215, 222, 223, 229, 230, 236, 237, 238, 244, 253, 280|—|—|
|`internal/gateway/recovery_test.go`|—|87|—|
|`internal/gateway/retry_test.go`|204|139, 139|—|
|`internal/gemini/client.go`|66|—|—|
|`internal/gemini/client_test.go`|55, 60, 89, 118, 120, 122, 162, 205|—|—|
|`internal/gemini/credit_test.go`|30, 34|—|—|
|`internal/gemini/native.go`|39|—|—|
|`internal/gemini/native_test.go`|52, 59, 81, 87, 103, 122, 136|—|—|
|`internal/gemini/oauth.go`|137|—|—|
|`internal/gemini/oauth_test.go`|49, 53, 62, 85, 89, 95, 98, 148, 154, 156, 158, 160, 162, 167, 171, 211, 213, 217, 242, 267, 269, 271, 279, 312, 314, 317, 326|—|—|
|`internal/gemini/renewal_test.go`|25|—|—|
|`internal/grok/credit_test.go`|22, 24, 32, 44|—|—|
|`internal/grok/login_save_test.go`|37, 40, 50|—|—|
|`internal/grok/oauth_test.go`|56, 60, 64, 100, 108, 123, 153, 176, 198|—|—|
|`internal/grok/renewal_test.go`|25|—|—|
|`internal/grok/stream.go`|66|—|—|
|`internal/grok/stream_test.go`|44, 45, 52, 54, 74, 91, 103, 127, 128, 129|—|—|
|`internal/identitytransport/mail.go`|34, 40|—|—|
|`internal/identitytransport/mail_test.go`|34, 43, 46, 64, 73, 75, 78, 87, 89, 92, 94|—|—|
|`internal/identitytransport/oauth.go`|40, 61|—|—|
|`internal/identitytransport/oauth_test.go`|40, 46, 69, 71|65|—|
|`internal/jobs/growth_buddy.go`|—|28|—|
|`internal/jobs/growth_state.go`|55, 122|—|—|
|`internal/kimi/client_test.go`|23, 25, 28, 99|—|—|
|`internal/kiro/chat.go`|208|—|—|
|`internal/kiro/client.go`|238|92, 113, 116, 124, 127, 131, 147, 150, 153, 158, 185|—|
|`internal/kiro/client_test.go`|87, 110, 112, 117, 119, 284, 289, 368|—|—|
|`internal/kiro/quota_test.go`|121|—|—|
|`internal/kiro/reasoning_test.go`|20|—|—|
|`internal/kiro/response_test.go`|70, 74, 75|—|—|
|`internal/kiro/token_selection_test.go`|15, 21|—|—|
|`internal/mobileclaw/chat.go`|72|—|—|
|`internal/mobileclaw/client.go`|117|—|—|
|`internal/mobileclaw/client_test.go`|31, 33, 35, 37, 56, 94|—|—|
|`internal/mobileclaw/login_test.go`|29, 31, 34, 36, 105, 107, 116|—|—|
|`internal/mobileclaw/provider_binding_test.go`|29, 32, 36, 39, 67|—|—|
|`internal/mobileclaw/refresh_test.go`|42, 57|—|—|
|`internal/officeace/callback_test.go`|28, 31, 38, 41|—|—|
|`internal/officeace/chat.go`|116|—|—|
|`internal/officeace/client_test.go`|83, 86, 91, 101, 202, 248, 250, 317, 346, 352, 417, 421, 425, 453, 456, 481, 483, 510, 551, 625|—|—|
|`internal/officeace/crypto.go`|—|65, 108, 109, 111, 113|—|
|`internal/officeace/login.go`|215, 303, 374, 451|—|—|
|`internal/officeace/models.go`|102, 132, 274|—|—|
|`internal/officeace/quota.go`|114, 593|—|—|
|`internal/officeace/refresh.go`|89|—|—|
|`internal/opencode/client_test.go`|62, 98, 105, 115, 131, 149|—|—|
|`internal/opencode/login_save_test.go`|35, 43|—|—|
|`internal/opencode/stream.go`|79|—|—|
|`internal/opencode/stream_test.go`|44, 69, 78, 95|—|—|
|`internal/protocol/anthropic.go`|—|221|—|
|`internal/protocol/native_messages.go`|—|121|—|
|`internal/provider/growth.go`|—|99|—|
|`internal/provider/reasoning_sources_test.go`|16|—|—|
|`internal/providerhttp/client.go`|103|155|—|
|`internal/providerhttp/client_test.go`|118, 130|—|—|
|`internal/providerhttp/search.go`|26|—|—|
|`internal/qoder/chat.go`|119|—|—|
|`internal/qoder/client.go`|168|94, 98, 113, 116, 121, 141, 185, 189|—|
|`internal/qoder/client_test.go`|124, 129, 170, 187, 214, 235, 248|—|—|
|`internal/qoder/login.go`|88|29, 44, 63, 80|—|
|`internal/qoder/quota_test.go`|70|—|—|
|`internal/qoder/rewards.go`|—|39, 47|—|
|`internal/qoder/rewards_test.go`|26, 34, 37, 70, 88, 91, 103, 128, 136|115|—|
|`internal/qoder/sign.go`|—|52, 69, 73, 80, 84, 88, 90, 92, 100, 109|—|
|`internal/qoder/tool_history_test.go`|109|—|—|
|`internal/registry/registry.go`|—|165|—|
|`internal/releaseinfo/check.go`|104|—|—|
|`internal/releaseinfo/rollback.go`|45|—|—|
|`internal/requestpolicy/reasoning.go`|—|97|—|
|`internal/requestpolicy/request_policy_test.go`|72, 73, 75, 76|—|—|
|`internal/requestpolicy/summary_test.go`|42, 43, 45, 46, 49, 50, 84|—|—|
|`internal/responsescompat/reasoning_details_test.go`|17, 36, 44|—|—|
|`internal/server/account_checkin_test.go`|68|—|—|
|`internal/server/account_model_publication_test.go`|25, 27, 32|—|—|
|`internal/server/account_model_sources_test.go`|20|—|—|
|`internal/server/account_model_sync_test.go`|25, 29, 84, 86|88|—|
|`internal/server/adapter_deadline_test.go`|28, 35|47|—|
|`internal/server/admin_contract_test.go`|110|151|—|
|`internal/server/admin_probe_test.go`|54|—|—|
|`internal/server/admin_sessions_test.go`|16, 81|—|—|
|`internal/server/alpha_search.go`|147|—|—|
|`internal/server/alpha_search_test.go`|203|—|—|
|`internal/server/anthropic.go`|168, 174, 258, 272|—|—|
|`internal/server/anthropic_history_test.go`|110, 151|—|—|
|`internal/server/anthropic_reply_test.go`|42, 57, 60, 79, 153, 154, 160, 177|30|—|
|`internal/server/anthropic_thinking_test.go`|54, 60, 63, 94, 108, 164, 186|—|—|
|`internal/server/anthropic_tools_test.go`|177, 209, 210, 216, 230, 315|—|—|
|`internal/server/antigravity_test.go`|41, 119, 126, 177, 222|—|—|
|`internal/server/audit_regression_test.go`|18, 21|—|—|
|`internal/server/auth_local_test.go`|56|—|—|
|`internal/server/auth_v1_test.go`|41|—|—|
|`internal/server/authentication_test.go`|52, 60, 119|—|—|
|`internal/server/bedrock_test.go`|55|—|—|
|`internal/server/browser_login_service_test.go`|146, 150|—|—|
|`internal/server/cancel_timeout_test.go`|53, 114, 154, 219|—|—|
|`internal/server/catalog_contract_test.go`|105, 146, 150, 153, 163, 165, 199|—|—|
|`internal/server/chat.go`|141, 147, 203, 227|—|—|
|`internal/server/chatgpt_reply_test.go`|28|—|—|
|`internal/server/client_profile_test.go`|27|—|—|
|`internal/server/client_timing_benchmark_test.go`|24|—|—|
|`internal/server/cline_test.go`|38, 40, 42, 130, 133, 140, 142, 144, 151, 174, 191, 194, 201, 203, 205, 212, 236, 258, 261, 268, 270, 272, 279, 302, 329|—|—|
|`internal/server/codex_catalog_test.go`|123, 123|94|—|
|`internal/server/commandcode_test.go`|36, 38, 40|—|—|
|`internal/server/cors_test.go`|50, 72|—|—|
|`internal/server/egress.go`|57|—|—|
|`internal/server/egress_test.go`|23, 44, 81, 109|—|—|
|`internal/server/fidelity_acceptance_test.go`|92, 107|—|—|
|`internal/server/fidelity_test.go`|26, 63, 64, 70, 88, 94|—|—|
|`internal/server/gemini_api_test.go`|57, 62, 64|—|—|
|`internal/server/gemini_cli_test.go`|41, 119, 126, 177, 222|—|—|
|`internal/server/grok_test.go`|43|—|—|
|`internal/server/group_model_mapping_test.go`|57, 171, 305, 326|124|—|
|`internal/server/groups_test.go`|53, 73, 156, 175, 207, 212|—|—|
|`internal/server/growth_actions_test.go`|68, 80, 100, 103, 125, 160, 162, 172, 398, 432, 467|—|—|
|`internal/server/growth_buddy_test.go`|152, 172|—|—|
|`internal/server/growth_remaining_test.go`|30, 42, 53, 56, 58|—|—|
|`internal/server/growth_test.go`|42, 46, 49, 94, 157, 159, 163, 189, 193, 196|—|—|
|`internal/server/key_save_failure_test.go`|67|—|—|
|`internal/server/keys_copy_test.go`|14, 59|—|—|
|`internal/server/kiro_continuation_test.go`|66, 79, 82, 85, 141, 142, 148|—|—|
|`internal/server/kiro_reasoning_test.go`|88, 294, 367, 368|—|—|
|`internal/server/kiro_response_test.go`|24, 26, 63, 64, 66, 103, 104, 105, 128, 130, 133, 159, 167, 183, 184|—|—|
|`internal/server/kiro_test.go`|30, 84, 85, 129, 159, 185, 187, 190, 233, 259, 261, 264, 317|—|—|
|`internal/server/messages_search_test.go`|177|—|—|
|`internal/server/metrics_test.go`|37, 38, 193|—|—|
|`internal/server/mobileclaw_compatibility_test.go`|38, 40, 42|—|—|
|`internal/server/model_references.go`|32|—|—|
|`internal/server/models.go`|150|—|—|
|`internal/server/native_protocol_test.go`|84|—|—|
|`internal/server/native_search_test.go`|49, 128, 141|—|—|
|`internal/server/native_subscription_test.go`|29, 78, 177, 217, 265, 443|—|—|
|`internal/server/new_model_tools_test.go`|45, 48, 73, 79, 85, 90, 176, 184|—|—|
|`internal/server/nonjson_http_test.go`|61, 77|105|—|
|`internal/server/nonjson_response_test.go`|33, 111, 141|—|—|
|`internal/server/nonstream_shape_test.go`|29, 65|—|—|
|`internal/server/official_api_compatibility_test.go`|41, 43, 45|—|—|
|`internal/server/opencode_test.go`|41, 43, 45|—|—|
|`internal/server/pool_integration_test.go`|22, 36|—|—|
|`internal/server/pricing_fallback_test.go`|161|—|—|
|`internal/server/pricing_session_contract_test.go`|23, 67, 132, 158, 172|—|—|
|`internal/server/product_test.go`|121, 123, 150, 152, 190, 199, 201, 209|—|—|
|`internal/server/prompt_recovery_test.go`|48, 50, 58, 60|—|—|
|`internal/server/provider_credentials_test.go`|16|—|—|
|`internal/server/provider_execution_benchmark_test.go`|34, 86, 111|—|—|
|`internal/server/provider_features_test.go`|41, 46, 50, 53, 74, 77, 118, 125, 127, 144, 149, 191, 221, 226, 280, 286, 314|—|—|
|`internal/server/provider_login_service_test.go`|44, 75, 78, 80, 140, 148, 186, 196, 198, 214|—|—|
|`internal/server/provider_quota_test.go`|35, 38, 40, 42, 44|—|—|
|`internal/server/provider_rewards_test.go`|19, 50, 53, 78, 80, 85|—|—|
|`internal/server/providers_test.go`|44, 89, 125, 128, 130, 175, 187, 217, 255, 290, 292|—|—|
|`internal/server/proxy_quality.go`|54|—|—|
|`internal/server/qoder_test.go`|28, 78, 109, 112, 165, 168, 210, 213, 233|—|—|
|`internal/server/quality_acceptance_test.go`|27, 78, 131, 148, 152, 156, 191, 260|—|—|
|`internal/server/rate_limit_billing_test.go`|50|—|—|
|`internal/server/ratelimit_test.go`|17|—|—|
|`internal/server/reasoning_live_test.go`|62, 87|67, 84|—|
|`internal/server/reasoning_normal_sources_test.go`|26, 82, 130, 168|—|—|
|`internal/server/reasoning_r4_live_test.go`|68|65|—|
|`internal/server/reasoning_r4_test.go`|40|—|—|
|`internal/server/reasoning_test.go`|24, 34, 140|—|—|
|`internal/server/response_connection_test.go`|118|—|—|
|`internal/server/responses.go`|295, 314|—|—|
|`internal/server/responses_failure_test.go`|39, 65, 118|—|—|
|`internal/server/retry_test.go`|68|—|—|
|`internal/server/rewards_contract_test.go`|112, 116, 119, 121, 140, 142, 145, 148, 152|—|—|
|`internal/server/search.go`|132, 138|—|—|
|`internal/server/security_regression_test.go`|30|—|—|
|`internal/server/settings_test.go`|37|—|—|
|`internal/server/source_capabilities_test.go`|72|—|—|
|`internal/server/source_status_test.go`|97, 98, 101|—|—|
|`internal/server/stream_semantics_test.go`|31, 38, 90, 155, 168, 171, 190, 216, 220, 232|—|—|
|`internal/server/stream_timing_test.go`|30, 37, 39, 97, 101, 113|—|—|
|`internal/server/summary_execution_benchmark_test.go`|35, 90, 93, 96, 121|—|—|
|`internal/server/summary_target_test.go`|31|—|—|
|`internal/server/systemone.go`|79, 111, 115|—|—|
|`internal/server/systemone_consumer_test.go`|25, 32|—|—|
|`internal/server/systemone_test.go`|38, 45, 86, 106, 113, 143, 156|—|—|
|`internal/server/teleagent_rewards_test.go`|27, 33, 35, 111, 116|—|—|
|`internal/server/teleagent_test.go`|31, 137, 139, 149, 212, 214|—|—|
|`internal/server/timing.go`|181|—|—|
|`internal/server/timing_test.go`|—|84|—|
|`internal/server/trae_test.go`|27, 72, 108, 140, 194, 214, 217, 235|—|—|
|`internal/server/unified_delivery_test.go`|41, 104, 105, 173, 221, 227, 231|157|—|
|`internal/server/unified_routing_test.go`|185|—|—|
|`internal/server/usage_query_test.go`|19|—|—|
|`internal/server/users_product_test.go`|140|—|—|
|`internal/server/users_test.go`|64, 227|—|—|
|`internal/server/vertex_test.go`|58|—|—|
|`internal/server/web_maintenance.go`|53, 54|73, 135|—|
|`internal/server/welfare_contract_test.go`|118, 140, 143, 147, 149, 152|—|—|
|`internal/server/workbuddy_features_test.go`|35, 76, 91, 132, 138, 141, 150, 204, 209, 212, 215, 267, 270, 299, 302, 332, 395|—|—|
|`internal/server/workbuddy_multimodal_network_test.go`|73, 94, 97, 100, 141|—|—|
|`internal/server/workbuddy_recovery_benchmark_test.go`|29|—|—|
|`internal/server/workbuddy_recovery_test.go`|46, 57, 59, 63, 74, 132, 135, 169, 178, 208, 211, 231, 359, 362, 400|—|—|
|`internal/server/workbuddy_retry_after_test.go`|40, 44, 54, 117, 154, 156, 181, 185|—|—|
|`internal/storage/account_codec.go`|—|122, 125, 139|—|
|`internal/storage/account_concurrency_test.go`|116|—|—|
|`internal/storage/admin_reset_test.go`|17|—|—|
|`internal/storage/admission_benchmark_test.go`|24, 53|—|—|
|`internal/storage/feature_limits_test.go`|107, 122|—|—|
|`internal/storage/model_defaults_test.go`|27|—|—|
|`internal/storage/model_mapping_test.go`|93, 97|—|—|
|`internal/storage/model_migration_files.go`|108|—|—|
|`internal/storage/model_migration_test.go`|88, 135, 138, 139, 163, 167, 192, 197, 221|—|—|
|`internal/storage/pool.go`|—|193|—|
|`internal/storage/pool_test.go`|109|—|—|
|`internal/storage/pricing_test.go`|20, 30, 31, 32, 33|—|—|
|`internal/storage/product_test.go`|127|—|—|
|`internal/storage/prompt_management_test.go`|56|—|—|
|`internal/storage/provider_settings_test.go`|36|—|—|
|`internal/storage/provider_test.go`|57, 58|—|—|
|`internal/storage/publication_test.go`|59|—|—|
|`internal/storage/teleagent_test.go`|20|—|—|
|`internal/storage/unified_models_test.go`|105, 216, 261|—|—|
|`internal/storage/usage_analysis_test.go`|20|—|—|
|`internal/storage/usage_journal.go`|112, 149, 226, 241, 242, 273|—|—|
|`internal/storage/usage_journal_test.go`|334|—|—|
|`internal/storage/usage_query_test.go`|14, 16, 63, 75, 84|—|—|
|`internal/storage/usage_test.go`|14, 15, 16|—|—|
|`internal/storage/workbuddy_settings_test.go`|22|—|—|
|`internal/store/compat_test.go`|39|18, 18, 38, 38|—|
|`internal/teleagent/chat.go`|95|—|—|
|`internal/teleagent/client_test.go`|81, 84, 86, 137, 167, 182, 232|229|—|
|`internal/teleagent/login_test.go`|26, 88, 125|—|—|
|`internal/teleagent/refresh_test.go`|31, 35, 39, 55|—|—|
|`internal/teleagent/rewards_test.go`|45, 52, 98, 131, 133, 139, 157, 162, 185|173|—|
|`internal/testproxy/proxy.go`|43, 50|—|—|
|`internal/trae/chat.go`|450|219, 252, 262, 287, 291, 301, 307, 318, 324, 343, 346, 352, 364, 404, 407, 419, 423, 427, 465, 502|—|
|`internal/trae/client.go`|300|113, 118, 130, 159, 163, 167, 235, 280, 306, 312, 325, 329, 332, 358, 369, 412, 435, 457, 486|—|
|`internal/trae/client_test.go`|85, 125, 154, 159, 188, 195, 222, 224, 244, 259, 281, 283|140|—|
|`internal/trae/credit_test.go`|28|—|—|
|`internal/trae/local_device.go`|70|—|—|
|`internal/trae/login.go`|—|37, 40, 55, 58, 59, 63, 91, 117, 127, 129, 129, 137, 146, 150, 158, 161, 165|129, 129|
|`internal/trae/rewards.go`|—|38, 79|—|
|`internal/trae/rewards_test.go`|34, 37, 40, 70, 73, 105|—|—|
|`internal/typesafe/client.go`|64, 129, 157, 167|—|—|
|`internal/typesafe/client_test.go`|50, 80, 93, 104|122|—|
|`internal/typesafe/login_save_test.go`|39|—|—|
|`internal/usage/health.go`|—|71|—|
|`internal/vertex/auth.go`|154|65|—|
|`internal/vertex/client.go`|105|—|—|
|`internal/vertex/client_test.go`|49|—|—|
|`internal/websearch/deepseek.go`|54|—|—|
|`internal/websearch/searxng.go`|100|—|—|
|`internal/websearch/searxng_test.go`|31, 35, 55|—|—|
|`internal/workbuddy/client.go`|271, 350|151|—|
|`internal/workbuddy/client_test.go`|52, 71, 100, 120, 138, 140|88|—|
|`internal/workbuddy/growth.go`|81|—|—|
|`internal/workbuddy/growth_actions_test.go`|32, 43, 53, 89, 91|—|—|
|`internal/workbuddy/growth_activity_test.go`|40|—|—|
|`internal/workbuddy/growth_buddy.go`|—|33, 41, 51, 64|—|
|`internal/workbuddy/growth_buddy_test.go`|40, 60, 74, 77, 80|—|—|
|`internal/workbuddy/growth_desktop_chat.go`|45|—|—|
|`internal/workbuddy/growth_desktop_test.go`|24, 39, 52, 79, 90, 92, 108|—|—|
|`internal/workbuddy/growth_test.go`|24, 31, 60, 107|—|—|
|`internal/workbuddy/models_capability_test.go`|13|—|—|
|`internal/workbuddy/retry_after_test.go`|22|—|—|
|`internal/workbuddy/rewards.go`|54|—|—|
|`internal/workbuddy/rewards_test.go`|24, 43|—|—|
|`internal/workbuddy/search.go`|62|—|—|
|`internal/workbuddy/search_test.go`|40, 68|86|—|
