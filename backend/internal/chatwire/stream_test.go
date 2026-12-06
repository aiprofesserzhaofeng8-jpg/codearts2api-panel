package chatwire

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestStreamChoiceAndToolBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name      string
		frames    []string
		success   bool
		emissions int
	}{
		{"empty stop", []string{`[{"index":0,"delta":{"role":"assistant"}}]`, `[{"index":0,"finish_reason":"stop"}]`}, false, 0},
		{"empty second choice", []string{`[{"index":0,"delta":{"content":"a"},"finish_reason":"stop"},{"index":1,"delta":{"role":"assistant"}}]`, `[{"index":1,"finish_reason":"stop"}]`}, false, 1},
		{"argument before name", []string{`[{"delta":{"tool_calls":[{"index":2,"function":{"arguments":"{"}}]}}]`, `[{"delta":{"tool_calls":[{"index":2,"id":"real","function":{"name":"fn","arguments":"}"}}]},"finish_reason":"tool_calls"}]`}, true, 2},
		{"truncated", []string{`[{"delta":{"tool_calls":[{"id":"c","function":{"name":"fn","arguments":"{"}}]},"finish_reason":"length"}]`}, true, 1},
		{"filter", []string{`[{"delta":{"role":"assistant"}}]`, `[{"finish_reason":"content_filter"}]`}, true, 2},
		{"array argument", []string{`[{"delta":{"tool_calls":[{"id":"c","function":{"name":"fn","arguments":"[]"}}]},"finish_reason":"tool_calls"}]`}, false, 0},
		{"empty tool finish", []string{`[{"delta":{"content":"x"},"finish_reason":"tool_calls"}]`}, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := 0
			gate := NewStream(func([]byte) error { n++; return nil }, func() error { return errors.New("invalid") })
			var err error
			for _, frame := range tc.frames {
				var choices []Choice
				if e := json.Unmarshal([]byte(frame), &choices); e != nil {
					t.Fatal(e)
				}
				err = gate.Chunk([]byte(frame), choices)
				if err != nil {
					break
				}
			}
			if (err == nil && gate.End(false)) != tc.success || n != tc.emissions {
				t.Fatalf("emissions=%d error=%v", n, err)
			}
		})
	}
}
