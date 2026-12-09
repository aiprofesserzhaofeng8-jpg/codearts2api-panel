package kiro

import (
	"encoding/json"
	"log"
	"math"
	"strconv"
	"strings"
)

// Count only known event names. Neither unknown headers nor event payloads
// belong in logs.
type streamReport struct {
	contextPercent *float64
	contextWindow  int // catalog input window of the selected model; 0 is unknown
	counts         map[string]int
	finish         string
	delivered      bool
}

func (r *streamReport) count(kind string) {
	switch kind {
	case "assistantResponseEvent", "codeEvent", "reasoningContentEvent", "toolUseEvent", "metadataEvent", "invalidStateEvent", "meteringEvent", "tokenUsageEvent", "messageMetadataEvent", "contextUsageEvent", "codeReferenceEvent", "followupPromptEvent", "citationEvent", "supplementaryWebLinksEvent", "toolResultEvent", "intentsEvent", "interactionComponentsEvent", "dryRunSucceedEvent", "initial-response":
	default:
		kind = "other"
	}
	if r.counts == nil {
		r.counts = make(map[string]int)
	}
	r.counts[kind]++
}

// contextEstimate converts Kiro's context occupancy into a client-facing
// prompt_tokens figure so clients can display context size and trigger
// compaction. It is marked estimated: the gateway ledger ignores it and the
// request remains unknown usage. No output estimate is fabricated.
func (r *streamReport) contextEstimate() map[string]any {
	if r.contextPercent == nil || r.contextWindow <= 0 {
		return nil
	}
	tokens := int64(math.Round(*r.contextPercent / 100 * float64(r.contextWindow)))
	if tokens <= 0 {
		return nil
	}
	return map[string]any{"prompt_tokens": tokens, "completion_tokens": 0, "total_tokens": tokens, "estimated": true}
}

func (r *streamReport) logFailure(requestID, model string) {
	pct := "unknown"
	if r.contextPercent != nil {
		pct = strconv.FormatFloat(*r.contextPercent, 'f', -1, 64)
	}
	log.Printf("Kiro response failure request=%q model=%q events=%v finish=%q delivered=%t context_percent=%s", requestID, model, r.counts, r.finish, r.delivered, pct)
}

func isFollowup(raw json.RawMessage) bool {
	switch string(raw) {
	case "", "null", "false", `""`:
		return false
	}
	return true
}

func metadataFinish(fields map[string]json.RawMessage) (string, error) {
	var details struct {
		Refusal map[string]json.RawMessage `json:"refusal"`
	}
	if raw := fields["stopDetails"]; len(raw) > 0 {
		if json.Unmarshal(raw, &details) != nil {
			return "", brokenStream("结束详情格式无效")
		}
		if details.Refusal != nil {
			return "content_filter", nil
		}
	}
	var reason string
	if raw := fields["stopReason"]; len(raw) > 0 && json.Unmarshal(raw, &reason) != nil {
		return "", brokenStream("结束原因格式无效")
	}
	switch strings.ToUpper(reason) {
	case "":
		return "", nil
	case "END_TURN", "STOP":
		return "stop", nil
	case "MAX_TOKENS", "LENGTH":
		return "length", nil
	case "TOOL_USE", "TOOL_CALL", "TOOL_USE_REQUEST":
		return "tool_calls", nil
	case "REFUSAL", "GUARDRAIL", "CONTENT_FILTER", "CONTENT_FILTERED":
		return "content_filter", nil
	default:
		return "", brokenStream("无法识别结束原因")
	}
}

// Kiro reports either inclusive input or separate uncached/read/write counts.
// The gateway's prompt total includes both cache buckets.
func tokenReceipt(o map[string]json.RawMessage) map[string]any {
	output, ok := tokenValue(o, "output_tokens", "outputTokens")
	if !ok {
		return nil
	}
	read, hasRead := tokenValue(o, "cache_read_input_tokens", "cacheReadInputTokens")
	write, hasWrite := tokenValue(o, "cache_write_input_tokens", "cacheWriteInputTokens")
	if (!hasRead && (o["cache_read_input_tokens"] != nil || o["cacheReadInputTokens"] != nil)) ||
		(!hasWrite && (o["cache_write_input_tokens"] != nil || o["cacheWriteInputTokens"] != nil)) {
		return nil
	}
	input, ok := tokenValue(o, "input_tokens", "inputTokens")
	if !ok {
		uncached, valid := tokenValue(o, "uncachedInputTokens")
		if !valid {
			return nil
		}
		input = uncached + read + write
	}
	if read+write > input {
		return nil
	}
	if o["totalTokens"] != nil {
		total, valid := tokenValue(o, "totalTokens")
		if !valid || total != input+output {
			return nil
		}
	}
	receipt := map[string]any{"prompt_tokens": input, "completion_tokens": output, "total_tokens": input + output}
	if hasRead || hasWrite {
		details := map[string]int64{}
		if hasRead {
			details["cached_tokens"] = read
		}
		if hasWrite {
			details["cache_creation_tokens"] = write
		}
		receipt["prompt_tokens_details"] = details
	}
	return receipt
}
