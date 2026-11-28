// SPDX-License-Identifier: LGPL-3.0-only
// Alpha-search envelope and text_result projection adapted from Wei-Shaw/sub2api
// openai_alpha_search.go, ba81c7fd758e425d67f856d601147ef0c5263d3f. See UPSTREAM.md.
package apicompat

import (
	"fmt"
	"strings"
)

// AlphaSearchResponse uses a unique request prefix so references from separate
// searches cannot collide. It does not manufacture encrypted state or token usage.
func AlphaSearchResponse(requestID string, results []WebSearchResult) map[string]any {
	rows := make([]map[string]any, 0, len(results))
	var output strings.Builder
	for i, r := range results {
		ref := fmt.Sprintf("%ssearch%d", requestID, i)
		rows = append(rows, map[string]any{"type": "text_result", "ref_id": ref, "url": r.URL, "title": r.Title})
		fmt.Fprintf(&output, "[%s] %s\n%s\n%s\n\n", ref, r.Title, r.URL, r.Snippet)
	}
	if len(rows) == 0 {
		output.WriteString("No search results found.")
	}
	return map[string]any{"output": output.String(), "results": rows}
}
