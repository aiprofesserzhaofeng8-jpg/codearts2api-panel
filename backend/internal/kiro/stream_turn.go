package kiro

import (
	"encoding/json"

	"codearts2api/internal/provider"
)

// Only the meaning of the decoded frames determines the outcome at clean EOF.
// Frame counts and context percentages are diagnostic.
type streamTurn struct {
	hasOutput  bool
	hasContext bool
	recognized bool // a known answer or metadata frame, possibly empty
	unhandled  bool
	usage      map[string]any
}

func (t *streamTurn) conclude(finish string, tools map[string]*streamTool) (string, error) {
	for _, tool := range tools {
		if !tool.stopped {
			return "", brokenStream("工具调用缺少结束事件")
		}
	}
	switch finish {
	case "tool_calls":
		if len(tools) == 0 {
			return "", brokenStream("工具结束原因缺少工具调用")
		}
	case "stop":
		if len(tools) > 0 {
			return "", brokenStream("结束原因与工具调用冲突")
		}
	case "content_filter", "length":
		return finish, nil
	}
	if !t.hasOutput {
		// A context receipt followed by clean EOF is a completed, possibly empty
		// turn. Deliver the normal protocol terminator without replaying it.
		if t.hasContext {
			return "stop", nil
		}
		if t.unhandled || !t.recognized {
			return "", brokenStream("响应缺少有效内容")
		}
		empty := &provider.EmptyCompletion{}
		if t.usage != nil {
			empty.UsageFrame, _ = json.Marshal(map[string]any{"choices": []any{}, "usage": t.usage})
		}
		return "", empty
	}
	if len(tools) > 0 {
		return "tool_calls", nil
	}
	return "stop", nil
}
