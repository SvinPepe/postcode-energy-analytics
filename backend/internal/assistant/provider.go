// Package assistant implements a bounded, read-only tool loop. It has no database
// handle: all access goes through the request-scoped, authorizing broker.
package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type Model struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Remote bool   `json:"remote"`
}
type Config struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Endpoint   string `json:"endpoint"`
	Model      string `json:"model"`
	KeyEnv     string `json:"key_env"`
	Folder     string `json:"folder,omitempty"`
	AuthScheme string `json:"auth_scheme,omitempty"`
}
type Client struct {
	Config Config
	key    string
	HTTP   *http.Client
}
type Service struct {
	Clients map[string]Client
	Order   []string
	Reserve func(context.Context) (bool, error)
}

// Config is installed by the operator, never accepted from a chat request.
// Users select opaque IDs; endpoints and credentials never reach the browser.
func FromEnv(reserve func(context.Context) (bool, error)) (Service, error) {
	configs := []Config{}
	if raw := os.Getenv("ASSISTANT_MODELS_JSON"); raw != "" {
		d := json.NewDecoder(strings.NewReader(raw))
		d.DisallowUnknownFields()
		if err := d.Decode(&configs); err != nil {
			return Service{}, errors.New("invalid ASSISTANT_MODELS_JSON")
		}
	} else if os.Getenv("YANDEX_API_KEY") != "" && os.Getenv("YANDEX_FOLDER_ID") != "" {
		folder := os.Getenv("YANDEX_FOLDER_ID")
		configs = append(configs, Config{ID: "yandex", Name: "DeepSeek в Yandex Cloud", Endpoint: "https://ai.api.cloud.yandex.net/v1/chat/completions", Model: "gpt://" + folder + "/deepseek-v4.1-flash", KeyEnv: "YANDEX_API_KEY", Folder: folder, AuthScheme: "Api-Key"})
	}
	s := Service{Clients: map[string]Client{}, Reserve: reserve}
	if len(configs) > 8 {
		return s, errors.New("at most eight assistant models")
	}
	for _, c := range configs {
		u, err := url.Parse(c.Endpoint)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || c.ID == "" || c.ID == "local" || len(c.ID) > 60 || c.Name == "" || c.Model == "" || c.KeyEnv == "" {
			return s, errors.New("invalid assistant model configuration")
		}
		if _, exists := s.Clients[c.ID]; exists {
			return s, errors.New("duplicate assistant model ID")
		}
		if c.AuthScheme == "" {
			c.AuthScheme = "Bearer"
		}
		if c.AuthScheme != "Bearer" && c.AuthScheme != "Api-Key" {
			return s, errors.New("unsupported assistant authentication scheme")
		}
		key := os.Getenv(c.KeyEnv)
		if key == "" {
			return s, fmt.Errorf("assistant model %s: key environment variable is empty", c.ID)
		}
		s.Clients[c.ID] = Client{Config: c, key: key, HTTP: &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
		s.Order = append(s.Order, c.ID)
	}
	return s, nil
}
func (s Service) Models() []Model {
	result := []Model{{ID: "local", Name: "Данные сервиса (без внешней модели)"}}
	for _, id := range s.Order {
		c := s.Clients[id]
		result = append(result, Model{ID: id, Name: c.Config.Name, Remote: true})
	}
	return result
}

type Function struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}
type Call struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	Function Function `json:"function"`
}
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	Calls   []Call `json:"tool_calls,omitempty"`
	CallID  string `json:"tool_call_id,omitempty"`
}

func (c Client) Complete(ctx context.Context, messages []Message) (Message, error) {
	definitions := []any{}
	for _, t := range []struct{ name, description string }{
		{"calculation", "Расход, стоимость, показания и тарифы выбранного ресурса и месяца"},
		{"alerts", "Детерминированные отклонения, основания и ограничения за выбранный месяц"},
		{"works", "Работы выбранного отделения, сроки и статусы, без персональных данных"},
	} {
		definitions = append(definitions, map[string]any{"type": "function", "function": map[string]any{"name": t.name, "description": t.description, "parameters": map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}}})
	}
	payload := map[string]any{"model": c.Config.Model, "messages": messages, "tools": definitions, "tool_choice": "auto", "max_completion_tokens": 1000}
	raw, err := json.Marshal(payload)
	if err != nil {
		return Message{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Config.Endpoint, bytes.NewReader(raw))
	if err != nil {
		return Message{}, errors.New("invalid provider request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", c.Config.AuthScheme+" "+c.key)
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
		return Message{}, errors.New("provider rejected request")
	}
	var result struct {
		Choices []struct {
			Message Message `json:"message"`
			Finish  string  `json:"finish_reason"`
		} `json:"choices"`
	}
	raw, err = io.ReadAll(io.LimitReader(resp.Body, (64<<10)+1))
	if err != nil || len(raw) > 64<<10 {
		return Message{}, errors.New("provider response too large")
	}
	if json.Unmarshal(raw, &result) != nil || len(result.Choices) != 1 {
		return Message{}, errors.New("invalid provider response")
	}
	choice := result.Choices[0]
	if choice.Finish != "stop" && choice.Finish != "tool_calls" {
		return Message{}, errors.New("incomplete provider response")
	}
	choice.Message.Role = "assistant"
	if len(choice.Message.Content) > 12000 || len(choice.Message.Calls) > 3 {
		return Message{}, errors.New("provider response exceeds limits")
	}
	return choice.Message, nil
}
