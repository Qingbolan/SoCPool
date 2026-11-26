package upstream

import (
	"encoding/json"
	"fmt"
)

// ToolStream owns only the bounded argument buffers needed to validate complete
// tool calls. Text deltas pass through without accumulating a response body.
type ToolStream struct {
	arguments map[string][]byte
	bytes     int64
	limit     int64
}

func NewToolStream(limit int64) *ToolStream {
	return &ToolStream{arguments: map[string][]byte{}, limit: limit}
}
func (t *ToolStream) Observe(f Frame) error {
	var v struct {
		Type    string `json:"type"`
		ItemID  string `json:"item_id"`
		Delta   string `json:"delta"`
		Choices []struct {
			Index int `json:"index"`
			Delta struct {
				ToolCalls []struct {
					Index    int `json:"index"`
					Function struct {
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"delta"`
		} `json:"choices"`
	}
	if json.Unmarshal(f.Data, &v) != nil {
		return nil
	}
	add := func(key, value string) error {
		t.bytes += int64(len(value))
		if t.bytes > t.limit {
			return fmt.Errorf("tool_arguments_too_large")
		}
		t.arguments[key] = append(t.arguments[key], value...)
		return nil
	}
	if v.Type == "response.function_call_arguments.delta" {
		if e := add(v.ItemID, v.Delta); e != nil {
			return e
		}
	}
	for _, c := range v.Choices {
		for _, call := range c.Delta.ToolCalls {
			if e := add(fmt.Sprintf("%d:%d", c.Index, call.Index), call.Function.Arguments); e != nil {
				return e
			}
		}
	}
	return nil
}
func (t *ToolStream) Complete() bool {
	for _, arguments := range t.arguments {
		if !json.Valid(arguments) {
			return false
		}
	}
	return true
}
