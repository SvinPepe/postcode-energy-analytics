package assistant

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

type Event struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	Data any    `json:"data,omitempty"`
}

func (c Client) Stream(ctx context.Context, messages []Message, emit func(Event)) (Message, error) {
	tokens := c.MaxTokens
	if tokens == 0 {
		tokens = 1000
	}
	tools := c.Tools
	if tools == nil {
		tools = ReadTools()
	}
	raw, _ := json.Marshal(map[string]any{"model": c.Config.Model, "messages": messages, "tools": tools, "tool_choice": "auto", "max_completion_tokens": tokens, "stream": true})
	req, err := http.NewRequestWithContext(ctx, "POST", c.Config.Endpoint, bytes.NewReader(raw))
	if err != nil {
		return Message{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.key != "" {
		req.Header.Set("Authorization", c.Config.AuthScheme+" "+c.key)
	}
	req.Header.Set("x-data-logging-enabled", "false")
	if c.Config.Folder != "" {
		req.Header.Set("OpenAI-Project", c.Config.Folder)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Message{}, errors.New("provider unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return Message{}, errors.New("provider rejected streaming request")
	}
	scanner := bufio.NewScanner(io.LimitReader(resp.Body, 1<<20))
	scanner.Buffer(make([]byte, 4096), 64<<10)
	result := Message{Role: "assistant"}
	calls := map[int]*Call{}
	finish := ""
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Finish *string `json:"finish_reason"`
				Delta  struct {
					Content string `json:"content"`
					Calls   []struct {
						Index    int      `json:"index"`
						ID       string   `json:"id"`
						Type     string   `json:"type"`
						Function Function `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(data), &chunk) != nil {
			return Message{}, errors.New("invalid provider stream")
		}
		for _, choice := range chunk.Choices {
			if choice.Finish != nil {
				finish = *choice.Finish
			}
			text := choice.Delta.Content
			if text != "" {
				result.Content += text
				if len(result.Content) > 24000 {
					return Message{}, errors.New("stream response exceeds limit")
				}
				emit(Event{Type: "delta", Text: text})
			}
			for _, part := range choice.Delta.Calls {
				if part.Index < 0 || part.Index >= 8 {
					return Message{}, errors.New("too many tool calls")
				}
				call := calls[part.Index]
				if call == nil {
					call = &Call{}
					calls[part.Index] = call
				}
				call.ID += part.ID
				call.Type += part.Type
				call.Function.Name += part.Function.Name
				call.Function.Arguments += part.Function.Arguments
				if len(call.Function.Arguments) > 8000 {
					return Message{}, errors.New("tool arguments exceed limit")
				}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return Message{}, errors.New("provider stream interrupted")
	}
	if finish != "stop" && finish != "tool_calls" {
		return Message{}, errors.New("provider stream incomplete")
	}
	for i := 0; i < len(calls); i++ {
		call := calls[i]
		if call == nil {
			return Message{}, errors.New("invalid tool order")
		}
		result.Calls = append(result.Calls, *call)
	}
	return result, nil
}
func ReadTools() []any {
	result := []any{}
	for _, t := range []struct{ name, description string }{{"calculation", "Расход, показания и тарифы выбранного отделения, ресурса и месяца"}, {"alerts", "Отклонения, основания и ограничения выбранного отделения"}, {"works", "Работы и сроки выбранного отделения"}} {
		result = append(result, map[string]any{"type": "function", "function": map[string]any{"name": t.name, "description": t.description, "parameters": map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}}})
	}
	return result
}
