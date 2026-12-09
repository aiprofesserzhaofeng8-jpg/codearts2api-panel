# Sub2API Responses compatibility

Source: https://github.com/Wei-Shaw/sub2api
Revision: ba81c7fd758e425d67f856d601147ef0c5263d3f

The Go files in this directory are derived from backend/internal/pkg/apicompat,
licensed under LGPL-3.0 (LICENSE), incorporating GPL-3.0 (COPYING).
Original authors: Wei-Shaw and Sub2API contributors.

Selected conversion files are copied verbatim; transport, account management and
validation live in internal/server. Source and build.sh allow rebuilding with
a modified compatibility library. See helpers.go for extracted shared helpers.

## Direct Messages message conversion (2026-11-07)

The request message functions in `anthropic_chat_messages.go` are extracted from
Sub2API revision `6b4b37db43443b5e88e424fe3c69602cc3810dfb`:

- `backend/internal/pkg/apicompat/chatcompletions_anthropic_bridge.go`:
  `anthropicMsgToChatMessages`, `anthropicUserToChatMessages`,
  `anthropicAssistantToChatMessages`, `anthropicThinkingToReasoningContent`.
- `backend/internal/pkg/apicompat/anthropic_to_responses.go`:
  `anthropicImageToDataURI`, `convertToolResultOutput`,
  `extractAnthropicTextFromBlocks`.

`messages-upstream.json` records the original source hashes and extraction list.
The original functions use the existing compatibility types; a narrow exported
entry point makes them available to `protocol`. The source is adapted, not an
unmodified copy. Local changes retain URL images (`AnthropicImageSource.URL`),
label tool-result media with the originating call ID, preserve empty tool-result
text, and join tool-result text with the pre-existing single-newline convention.

`protocol` validates content first, rejects unsupported attachments, restores
ordinary reasoning and opaque native history, retains assistant images/text
boundaries and exact tool-result text, and keeps parallel tool results adjacent.
It retains its own top-level control and system-prompt contracts. The extracted
bridge does not own routing, account selection, retries or any transport.

The rest of this package retains the base revision above. Response/SSE conversion
and gateway service code from this newer revision were not imported. Keep the
local regression tests when updating these functions, and review both source
manifests rather than treating the whole package as a single upstream snapshot.

## Gemini tool metadata preservation (2026-11-15)

Local amendments to `types.go`, `chatcompletions_responses_bridge.go`, `responses_stream_event_wire.go`, and
`anthropic_chat_messages.go` preserve optional opaque `extra_content` on tool
calls, Responses output items and Messages tool_use blocks. Stream final items
and replayed input retain the same bytes. This extends the existing copied
converters; no extra upstream files or dependencies were copied. Original
source hashes remain unchanged in the manifests; they describe upstream, not
these amended local files. LGPL terms continue to apply.

This is a gateway extension for clients that retain unknown tool metadata, not
a claim that all official SDKs preserve it. A local Pi fixture showed that its
OpenAI-compatible client drops it. No signature cache, fake signature or model
switching was added to hide that client limitation.

## Opaque reasoning extension (2026-11-16)

Local amendments retain raw `reasoning_details` arrays on Chat messages/deltas
and Responses reasoning output items, including streamed terminal items and
replayed assistant/tool history. They are an explicit compatibility extension,
not native OpenAI encrypted_content. User-turn boundaries clear inherited
opaque data. No server cache, fake signature, decryption or model switch is used.
Original source-file hashes above remain upstream hashes, not modified-local hashes.
Clients that discard unknown item fields cannot use this extension reliably.

## Adapted-source verification (2026-11-16)

`upstream.json.source_files` still records the original upstream hashes.
`adapted_source_files` records the reviewed local hashes and reasons for the
three modified base files. `scripts/check-sub2api-compat.py` checks local bytes
against the appropriate hash, independently fetches/verifies pinned upstream
originals and tests, then runs upstream and local regression tests together.
Downloaded tests use an upstream_ prefix, so local tests are not overwritten.
Unrecorded drift still fails; do not rewrite provenance hashes to bless edits.

`make check` runs `--local-only` without network access. CI and Release run the
full pinned-source and regression check before artifacts can be published.

## Native protocol routing alignment

The existing converters and local fixes remain in use for cross-protocol calls.
Same-protocol Messages/Responses now bypass them. Native transport is adapted
to this project's providerhttp SSE parser, error types, prompt-policy hooks and
usage ledger instead of importing Sub2API's Gin handlers. See
../provider/protocol-UPSTREAM.md for selection/rule extraction and the protocol
alignment plan for the preserved stateful API restrictions.

## Claude Code hosted search response emulation (2026-11-28)

`websearch_emulation.go` adapts `backend/internal/service/gateway_websearch_emulation.go`
from the base revision `ba81c7fd758e425d67f856d601147ef0c5263d3f`:
`buildSearchResultBlocks`, `buildTextSummary`, the envelope from
`writeWebSearchNonStreamResponse`, and the event order/blocks from
`writeWebSearchStreamResponse` and its `writeSSE*` helpers.

The local library only formats results and emits transport-free events. HTTP,
service selection, authorization, reservations and the search ledger remain in
the existing server/storage components. No Gin handlers, upstream account
manager or provider SDKs are imported. Local token fields are zero compatibility
values (not estimated billed usage); the existing search ledger keeps token
usage unknown. The final usage reports one actual search request. Stream writes
stop at the first error. LGPL-3.0 terms and the package license files apply.

## Codex standalone search (2026-11-28)

`alpha_search.go` adapts the `output` / `results` envelope and `text_result`
projection from `openAIAlphaSearchResponseFromResponsesSSE` and
`collectOpenAIAlphaSearchURLCitations` in Sub2API's
`backend/internal/service/openai_alpha_search.go`, base revision
`ba81c7fd758e425d67f856d601147ef0c5263d3f`. Results come directly from the existing
search service, carry per-request references and keep an explicit empty array.
No encrypted output, estimated tokens, or citation contents are fabricated.

`../chatgpt/alpha_search.go` separately adapts that source's API/Codex endpoint
selection, minimal search headers and removal of Responses-only request fields.
It uses the existing provider HTTP transport and immutable credentials. Native
responses remain opaque, including large integers and encrypted output. Tool
endpoint 401/403/404/405 are request-terminal errors with no model-account health
side effects. The Sub2API scheduler, PAT credential discovery and hosted-search
fallback are not imported. Existing native Responses forwarding is unchanged.
Both adapted files are LGPL-3.0-only, using this directory's LICENSE and COPYING.

The external-query parser is a local implementation of Codex 0.172.0's captured
`SearchRequest` subset. Protocol reference:
https://github.com/openai/codex/blob/rust-v0.172.0/codex-rs/codex-api/src/search.rs
No Rust implementation or tool descriptions are copied into production files.

## Chat tool completion and output order (2026-12-06)

The gateway receives partial arguments when generation ends with `length` or
`content_filter`. The terminal event is `response.completed` with response status `incomplete`, as in pinned revision `ba81c7f`.
Each function with complete JSON arguments emits its normal arguments-done
event and completes. A custom tool requires a string-valued input field and
emits its custom input-done event. Invalid or unfinished arguments close only
the affected streaming tool item as incomplete and suppress its argument completion. Buffered responses omit invalid calls. Tool search accepts an object with a string query and an optional integer limit.
The bridge waits for the tool name and call ID before
announcing an item. At stream end it assigns a missing call ID once. Output
indices are assigned at announcement and terminal items retain their IDs and
order. Reserved but unfilled slots are omitted. The existing reasoning-only
text fallback remains covered by the regression test.

## Refusal and streamed reasoning_details (2026-12-09)

The local `responsesItemWire` includes nonempty `reasoning_details` on streamed
reasoning items. Each array element retains its raw JSON numbers and key order.
`response.completed` already serializes the typed `ResponsesResponse.Output`
directly. Both wire paths omit the field when the array is empty.

Chat refusal becomes a Responses message content part. For mixed messages the
text part precedes refusal. SSE carries each fragment in `response.refusal.delta`
and the complete string in `response.refusal.done`. A refusal that arrives before
any text retains its chunk boundaries until the first text or the end of the
message establishes its content index (1 with text, 0 alone).

The refusal part shape follows `messageContentWire` in Sub2API revision
`874e1b3` (`backend/internal/pkg/apicompat/responses_stream_event_wire.go`).
In that revision, `BufferedResponseAccumulator.BuildOutput` uses the same
part order and `ResponsesToChatCompletions` maps refusal back to Chat in
`responses_to_chatcompletions.go`. The local bridge keeps its existing finish
reason handling and emits the [Responses streaming events](https://developers.openai.com/api/reference/resources/responses/streaming-events).

A replay of the gateway's refusal-only SSE through Pi 1.8.0's Responses parser
produced one text block and a normal stop. In Codex CLI 0.174.0, the
[content enum](https://github.com/openai/codex/blob/rust-v0.174.0/codex-rs/protocol/src/models.rs#L955)
has no refusal variant. Its [SSE reader](https://github.com/openai/codex/blob/rust-v0.174.0/codex-rs/codex-api/src/sse/responses.rs#L409)
skips unrecognized events and drops a message item that it cannot deserialize.
A refusal-only turn can therefore finish without visible text in that client.
