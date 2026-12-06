package chatwire

import (
	"bytes"
	"encoding/json"
	"strings"

	"codearts2api/internal/provider"
)

// Choice contains only fields needed to decide whether a raw Chat chunk can be
// forwarded. The downstream receives the original bytes, including extensions.
type Choice struct {
	Index int `json:"index"`
	Delta *struct {
		Content   json.RawMessage   `json:"content"`
		Reasoning string            `json:"reasoning"`
		Thinking  string            `json:"reasoning_content"`
		Details   []json.RawMessage `json:"reasoning_details"`
		Blocks    []json.RawMessage `json:"anthropic_thinking_blocks"`
		Refusal   string            `json:"refusal"`
		Tools     []struct {
			Index    int
			ID, Type string
			Function struct{ Name, Arguments string }
		} `json:"tool_calls"`
	} `json:"delta"`
	Finish string `json:"finish_reason"`
}

type callState struct {
	id, name string
	args     strings.Builder
}

type choiceState struct {
	payload, finished bool
	calls             map[int]*callState
}

type Stream struct {
	// CodeArts encodes a zero-input tool with no argument bytes. Its Messages
	// bridge already represents that case as an empty input object.
	AllowEmptyArguments         bool
	choices                     map[int]*choiceState
	emit                        func([]byte) error
	invalid                     func() error
	pending                     [][]byte
	pendingBytes, argumentBytes int
	started, emptyStop          bool
}

func NewStream(emit func([]byte) error, invalid func() error) *Stream {
	return &Stream{choices: make(map[int]*choiceState), emit: emit, invalid: invalid}
}

func (s *Stream) Chunk(b []byte, choices []Choice) error {
	if s.emptyStop && len(choices) > 0 {
		return s.invalid()
	}
	for _, ch := range choices {
		state := s.choices[ch.Index]
		if state == nil {
			if ch.Index < 0 || len(s.choices) >= 128 {
				return s.invalid()
			}
			state = &choiceState{}
			s.choices[ch.Index] = state
		}
		if state.finished || ch.Delta == nil && ch.Finish == "" {
			return s.invalid()
		}
		if d := ch.Delta; d != nil {
			state.payload = state.payload || hasContent(d.Content) || d.Thinking != "" || d.Reasoning != "" ||
				d.Refusal != "" || len(d.Details) > 0 || len(d.Blocks) > 0
			for _, call := range d.Tools {
				if call.Type != "" && call.Type != "function" || call.Index < 0 {
					return s.invalid()
				}
				if state.calls == nil {
					state.calls = make(map[int]*callState)
				}
				t := state.calls[call.Index]
				if t == nil {
					if len(state.calls) >= 128 {
						return s.invalid()
					}
					t = &callState{}
					state.calls[call.Index] = t
				}
				if call.ID != "" {
					if t.id != "" && t.id != call.ID {
						return s.invalid()
					}
					t.id = call.ID
				}
				if call.Function.Name != "" {
					if t.name != "" && t.name != call.Function.Name {
						return s.invalid()
					}
					t.name = call.Function.Name
				}
				part := call.Function.Arguments
				if t.args.Len()+len(part) > 4<<20 || s.argumentBytes+len(part) > 8<<20 {
					return s.invalid()
				}
				s.argumentBytes += len(part)
				t.args.WriteString(part)
				state.payload = state.payload || t.id != "" || t.name != "" || len(part) > 0
			}
		}
		if ch.Finish != "" {
			if ch.Finish == "stop" && len(choices) == 1 && s.onlyEmptyChoice() {
				// A cumulative usage receipt can follow the stop frame.
				s.emptyStop = true
				continue
			}
			if !state.complete(ch.Finish, s.AllowEmptyArguments) {
				return s.invalid()
			}
			state.finished = true
		}
		s.started = s.started || state.payload || state.finished
	}
	if !s.started {
		if len(s.pending) >= 256 || s.pendingBytes+len(b) > 256<<10 {
			return s.invalid()
		}
		s.pending = append(s.pending, bytes.Clone(b))
		s.pendingBytes += len(b)
		return nil
	}
	pending := s.pending
	s.pending = nil
	for _, p := range pending {
		if err := s.emit(p); err != nil {
			return err
		}
	}
	return s.emit(b)
}

// Content is a JSON string or a nonempty array of content parts.
func hasContent(raw json.RawMessage) bool {
	if len(raw) < 2 {
		return false
	}
	switch raw[0] {
	case '"':
		return len(raw) > 2
	case '[':
		return len(bytes.TrimSpace(raw[1:len(raw)-1])) > 0
	default:
		return false
	}
}

func (c *choiceState) complete(reason string, allowEmpty bool) bool {
	if reason == "length" || reason == "content_filter" {
		return true
	}
	if !c.payload || reason == "tool_calls" && len(c.calls) == 0 {
		return false
	}
	ids := map[string]bool{}
	for _, call := range c.calls {
		args := strings.TrimSpace(call.args.String())
		if call.id == "" || ids[call.id] || call.name == "" {
			return false
		}
		ids[call.id] = true
		if allowEmpty && call.args.Len() == 0 {
			continue
		}
		if len(args) == 0 || args[0] != '{' || !json.Valid([]byte(args)) {
			return false
		}
	}
	return true
}

func (s *Stream) onlyEmptyChoice() bool {
	if s.started || len(s.choices) != 1 {
		return false
	}
	for _, choice := range s.choices {
		return !choice.payload && len(choice.calls) == 0
	}
	return false
}

// EndFailure classifies a rejected terminal frame without treating an empty
// role as a missing finish after content or a malformed tool call.
func (s *Stream) EndFailure(incomplete error) error {
	if s.onlyEmptyChoice() {
		return &provider.EmptyCompletion{}
	}
	return incomplete
}

// End handles providers with an authoritative outer finish event separately
// from providers that require a finish_reason on every choice.
func (s *Stream) End(outerFinish bool) bool {
	if len(s.choices) == 0 {
		return false
	}
	for _, c := range s.choices {
		if !c.finished && !(outerFinish && c.complete("", s.AllowEmptyArguments)) {
			return false
		}
	}
	return true
}

// Preserve the original failure and expose buffered metadata only to usage
// and retry observers. It never reaches a client or a successful aggregate.
type bufferedError struct {
	error
	frames [][]byte
}

func (e *bufferedError) Unwrap() error               { return e.error }
func (e *bufferedError) UndeliveredFrames() [][]byte { return e.frames }
func (s *Stream) Finish(err *error) {
	if *err != nil && len(s.pending) > 0 {
		*err = &bufferedError{error: *err, frames: s.pending}
	}
}
