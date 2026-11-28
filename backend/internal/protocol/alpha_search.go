package protocol

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

// AlphaSearchQuery is the external search subset of Codex's standalone protocol.
// Native upstreams receive the full original request instead.
type AlphaSearchQuery struct{ Query string }

func AlphaSearchQueries(body []byte) ([]AlphaSearchQuery, error) {
	fail := func() ([]AlphaSearchQuery, error) {
		return nil, fmt.Errorf("外部搜索支持 commands.search_query（1–4 条）和 response_length；暂不支持网页打开、图片搜索、域名、时间或地域筛选")
	}
	var req struct {
		Commands map[string]json.RawMessage
		Settings map[string]json.RawMessage
	}
	if json.Unmarshal(body, &req) != nil {
		return fail()
	}
	for k, v := range req.Commands {
		switch k {
		case "search_query":
		case "response_length":
			var length string
			if json.Unmarshal(v, &length) != nil || (length != "short" && length != "medium" && length != "long") {
				return fail()
			}
		default:
			return fail()
		}
	}
	for k, v := range req.Settings {
		switch k {
		case "external_web_access":
			var live bool
			if json.Unmarshal(v, &live) != nil || !live {
				return nil, fmt.Errorf("外部搜索仅支持实时访问，不能满足 cached-only 搜索")
			}
		case "allowed_callers":
			var callers []string
			if json.Unmarshal(v, &callers) != nil {
				return fail()
			}
			for _, c := range callers {
				if c != "direct" {
					return fail()
				}
			}
		case "search_context_size":
			var size string
			if json.Unmarshal(v, &size) != nil || (size != "low" && size != "medium" && size != "high") {
				return fail()
			}
		default:
			return fail()
		}
	}
	var raw []map[string]json.RawMessage
	if json.Unmarshal(req.Commands["search_query"], &raw) != nil || len(raw) < 1 || len(raw) > 4 {
		return fail()
	}
	out := make([]AlphaSearchQuery, 0, len(raw))
	for _, row := range raw {
		for k := range row {
			if k != "q" {
				return fail()
			}
		}
		var q string
		if json.Unmarshal(row["q"], &q) != nil {
			return fail()
		}
		q = strings.TrimSpace(q)
		if n := utf8.RuneCountInString(q); n < 2 || n > 4096 {
			return nil, fmt.Errorf("搜索词须为 2–4096 个字符")
		}
		out = append(out, AlphaSearchQuery{Query: q})
	}
	return out, nil
}
