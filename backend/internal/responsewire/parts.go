package responsewire

import (
	"encoding/json"
	"strings"

	"codearts2api/internal/providerhttp"
)

// Responses identifies an output item by ID or output_index. Keep separate
// prefixes for each content/summary part until the final snapshot arrives.
type textPart struct {
	item  *outputItem
	index int
	kind  string
}
type outputItem struct {
	id    string
	index int
}

type textReplay struct {
	byID        map[string]*outputItem
	byIndex     map[int]*outputItem
	parts       map[textPart]*strings.Builder
	last        map[string]textPart
	count, size int
	chunks      *providerhttp.Chunks
	name        string
}

func newTextReplay(c *providerhttp.Chunks, name string) *textReplay {
	return &textReplay{byID: map[string]*outputItem{}, byIndex: map[int]*outputItem{}, parts: map[textPart]*strings.Builder{}, last: map[string]textPart{}, chunks: c, name: name}
}

func eventIndex(raw json.RawMessage, missing int) int {
	if len(raw) == 0 {
		return missing
	}
	var n *int
	if json.Unmarshal(raw, &n) != nil || n == nil || *n < 0 {
		return -2
	}
	return *n
}

func (s *textReplay) bind(id string, index int) (*outputItem, error) {
	if index < -1 || len(id) > 1024 {
		return nil, providerhttp.InvalidResponseEvent(s.name)
	}
	if id == "" && index == -1 {
		index = 0
	}
	item := s.byID[id]
	if byIndex := s.byIndex[index]; byIndex != nil {
		if item != nil && item != byIndex {
			return nil, providerhttp.InvalidResponseEvent(s.name)
		}
		item = byIndex
	}
	if item == nil {
		if s.count >= 1024 {
			return nil, providerhttp.InvalidResponseEvent(s.name)
		}
		s.count++
		item = &outputItem{index: -1}
	}
	if id != "" {
		if item.id != "" && item.id != id {
			return nil, providerhttp.InvalidResponseEvent(s.name)
		}
		item.id = id
		s.byID[id] = item
	}
	if index >= 0 {
		if item.index >= 0 && item.index != index {
			return nil, providerhttp.InvalidResponseEvent(s.name)
		}
		item.index = index
		s.byIndex[index] = item
	}
	return item, nil
}

func (s *textReplay) write(id string, index, part int, kind, text string, snapshot bool) error {
	item, err := s.bind(id, index)
	if err != nil {
		return err
	}
	if part < 0 {
		return providerhttp.InvalidResponseEvent(s.name)
	}
	key := textPart{item, part, kind}
	buf := s.parts[key]
	if buf != nil && snapshot {
		var ok bool
		text, ok = strings.CutPrefix(text, buf.String())
		if !ok {
			return providerhttp.InvalidResponseEvent(s.name)
		}
	}
	if text == "" {
		return nil
	}
	field := "reasoning_content"
	switch kind {
	case "output_text":
		field = "content"
	case "refusal":
		field = "refusal"
	}
	// A later part is already visible on this Chat field. Appending a
	// missing prefix from an earlier part here would scramble the text.
	if last, ok := s.last[field]; ok && last != key && (buf != nil || last.item == item && last.index > part || item.index >= 0 && last.item.index > item.index) {
		return providerhttp.InvalidResponseEvent(s.name)
	}
	s.last[field] = key
	if s.size+len(text) > 32<<20 || buf == nil && len(s.parts) >= 4096 {
		return providerhttp.InvalidResponseEvent(s.name)
	}
	if buf == nil {
		buf = new(strings.Builder)
		s.parts[key] = buf
	}
	buf.WriteString(text)
	s.size += len(text)
	if err := s.chunks.Start(); err != nil {
		return err
	}
	return s.chunks.Send(map[string]string{field: text}, nil)
}

func (s *textReplay) snapshot(item map[string]json.RawMessage, index int) error {
	id := providerhttp.Field(item, "id")
	for _, field := range []string{"summary", "content"} {
		if len(item[field]) == 0 {
			continue
		}
		var parts []map[string]json.RawMessage
		if json.Unmarshal(item[field], &parts) != nil {
			return providerhttp.InvalidResponseEvent(s.name)
		}
		for i, p := range parts {
			kind := providerhttp.Field(p, "type")
			value := "text"
			switch kind {
			case "output_text", "summary_text", "reasoning_text":
			case "refusal":
				value = "refusal"
			default:
				continue
			}
			if err := s.write(id, index, i, kind, providerhttp.Field(p, value), true); err != nil {
				return err
			}
		}
	}
	return nil
}
