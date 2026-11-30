package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

var Roles = []string{"employee", "branch_manager", "city_manager", "regional_manager", "federal_manager", "operations", "admin"}

type Policy struct {
	StrictNumbers    bool              `json:"strict_numbers"`
	DailyCalls       int               `json:"daily_calls"`
	MaxSteps         int               `json:"max_steps"`
	MaxTokens        int               `json:"max_tokens"`
	TimeoutSeconds   int               `json:"timeout_seconds"`
	HistoryTurns     int               `json:"history_turns"`
	RetentionMinutes int               `json:"retention_minutes"`
	ActionRoles      []string          `json:"action_roles"`
	Defaults         map[string]string `json:"defaults"`
}

func DefaultPolicy() Policy {
	return Policy{DailyCalls: 100, MaxSteps: 8, MaxTokens: 1800, TimeoutSeconds: 60, HistoryTurns: 12, RetentionMinutes: 1440, ActionRoles: []string{"operations", "branch_manager", "admin"}, Defaults: map[string]string{}}
}

type ManagedModel struct {
	Config
	APIKey   string   `json:"api_key,omitempty"`
	HasKey   bool     `json:"has_key"`
	Enabled  bool     `json:"enabled"`
	Roles    []string `json:"roles"`
	SourceID string   `json:"source_id,omitempty"`
}
type Settings struct {
	Policy   Policy         `json:"policy"`
	Models   []ManagedModel `json:"models"`
	Revision int64          `json:"revision"`
}
type Runtime struct {
	mu      sync.RWMutex
	state   Settings
	vault   vault
	reserve func(context.Context, int) (bool, error)
	allowed map[string]bool
}

func NewRuntime(path, secret string, base Service, reserve func(context.Context, int) (bool, error)) (*Runtime, error) {
	r := &Runtime{vault: newVault(path, secret), reserve: reserve, allowed: map[string]bool{"https://ai.api.cloud.yandex.net": true, "http://host.docker.internal:11434": true, "http://127.0.0.1:11434": true, "http://localhost:11434": true}}
	for _, origin := range strings.Split(os.Getenv("ASSISTANT_ALLOWED_ORIGINS"), ",") {
		if origin = strings.TrimSpace(origin); origin != "" {
			r.allowed[origin] = true
		}
	}
	r.state = Settings{Policy: DefaultPolicy(), Models: []ManagedModel{}, Revision: 1}
	for _, id := range base.Order {
		c := base.Clients[id]
		if u, err := url.Parse(c.Config.Endpoint); err == nil {
			r.allowed[u.Scheme+"://"+u.Host] = true
		}
		r.state.Models = append(r.state.Models, ManagedModel{Config: c.Config, APIKey: c.key, HasKey: c.key != "", Enabled: true, Roles: append([]string(nil), Roles...)})
	}
	if len(base.Order) > 0 {
		for _, role := range Roles {
			r.state.Policy.Defaults[role] = base.Order[0]
		}
	}
	if path != "" {
		raw, err := r.vault.load()
		if err == nil {
			if err = json.Unmarshal(raw, &r.state); err != nil {
				return nil, err
			}
		} else if !os.IsNotExist(err) {
			return nil, err
		}
	}
	return r, nil
}
func (r *Runtime) snapshot() Settings {
	raw, _ := json.Marshal(r.state)
	var copy Settings
	json.Unmarshal(raw, &copy)
	return copy
}
func (r *Runtime) Settings() Settings {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s := r.snapshot()
	for i := range s.Models {
		s.Models[i].HasKey = s.Models[i].APIKey != ""
		s.Models[i].APIKey = ""
		s.Models[i].SourceID = ""
	}
	return s
}
func (r *Runtime) Policy() Policy  { r.mu.RLock(); defer r.mu.RUnlock(); return r.snapshot().Policy }
func (r *Runtime) Revision() int64 { r.mu.RLock(); defer r.mu.RUnlock(); return r.state.Revision }
func (r *Runtime) Save(s Settings) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s.Revision != r.state.Revision {
		return errors.New("Настройки изменились. Перечитайте их перед сохранением.")
	}
	p := s.Policy
	if p.DailyCalls < 1 || p.DailyCalls > 10000 || p.MaxSteps < 2 || p.MaxSteps > 32 || p.MaxTokens < 128 || p.MaxTokens > 8192 || p.TimeoutSeconds < 10 || p.TimeoutSeconds > 180 || p.HistoryTurns < 1 || p.HistoryTurns > 50 || p.RetentionMinutes < 5 || p.RetentionMinutes > 10080 || len(s.Models) > 24 {
		return errors.New("Значения выходят за допустимые пределы настроек.")
	}
	for _, role := range p.ActionRoles {
		if !slices.Contains(Roles, role) {
			return errors.New("Неизвестная роль для действий.")
		}
	}
	old := map[string]ManagedModel{}
	for _, m := range r.state.Models {
		old[m.ID] = m
	}
	seen := map[string]bool{}
	for i := range s.Models {
		m := &s.Models[i]
		u, err := url.Parse(m.Endpoint)
		if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !r.allowed[u.Scheme+"://"+u.Host] || u.Path != "/v1/chat/completions" {
			return errors.New("Этот сервер провайдера не разрешён. Используйте разрешённый адрес с путём /v1/chat/completions.")
		}
		if m.ID == "" || len(m.ID) > 60 || m.ID == "local" || seen[m.ID] || m.Name == "" || utf8.RuneCountInString(m.Name) > 120 || len(m.Model) > 512 || len(m.Folder) > 200 || strings.ContainsAny(m.APIKey+m.Folder, "\r\n") || (m.Enabled && m.Model == "") || len(m.APIKey) > 4096 {
			return errors.New("Проверьте идентификатор, название, URI модели и ключ.")
		}
		seen[m.ID] = true
		if m.AuthScheme == "" {
			m.AuthScheme = "Bearer"
		}
		if m.AuthScheme != "Bearer" && m.AuthScheme != "Api-Key" {
			return errors.New("Выберите авторизацию Bearer или Api-Key.")
		}
		for _, role := range m.Roles {
			if !slices.Contains(Roles, role) {
				return errors.New("Неизвестная роль для модели.")
			}
		}
		if m.APIKey == "" {
			id := m.ID
			if m.SourceID != "" {
				id = m.SourceID
			}
			if prior, ok := old[id]; ok {
				previous, _ := url.Parse(prior.Endpoint)
				if previous.Scheme+"://"+previous.Host == u.Scheme+"://"+u.Host {
					m.APIKey = prior.APIKey
				}
			}
		}
		if u.Hostname() == "ai.api.cloud.yandex.net" && (m.APIKey == "" || m.Folder == "") {
			return errors.New("Для Yandex Cloud нужны каталог и ключ API.")
		}
		m.HasKey = m.APIKey != ""
		m.SourceID = ""
	}
	for role, id := range p.Defaults {
		if !slices.Contains(Roles, role) {
			return errors.New("Неизвестная роль для модели по умолчанию.")
		}
		if id == "" || id == "local" {
			continue
		}
		found := false
		for _, m := range s.Models {
			if m.ID == id && m.Enabled && slices.Contains(m.Roles, role) {
				found = true
			}
		}
		if !found {
			return errors.New("Модель по умолчанию должна быть включена и доступна указанной роли.")
		}
	}
	s.Revision++
	raw, _ := json.Marshal(s)
	if err := r.vault.save(raw); err != nil {
		return err
	}
	r.state = s
	return nil
}
func (r *Runtime) ServiceFor(role string) Service {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p := r.state.Policy
	s := Service{Clients: map[string]Client{}, Policy: p}
	s.Reserve = func(ctx context.Context) (bool, error) {
		if r.reserve == nil {
			return false, nil
		}
		return r.reserve(ctx, p.DailyCalls)
	}
	for _, m := range r.state.Models {
		u, err := url.Parse(m.Endpoint)
		if err != nil || !r.allowed[u.Scheme+"://"+u.Host] || !m.Enabled || !slices.Contains(m.Roles, role) {
			continue
		}
		s.Order = append(s.Order, m.ID)
		s.Clients[m.ID] = Client{Config: m.Config, key: m.APIKey, MaxTokens: p.MaxTokens, HTTP: &http.Client{Timeout: time.Duration(p.TimeoutSeconds) * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	}
	return s
}
func (r *Runtime) Catalog(ctx context.Context, id string) ([]string, error) {
	r.mu.RLock()
	var selected *ManagedModel
	for _, m := range r.state.Models {
		if m.ID == id {
			u, err := url.Parse(m.Endpoint)
			if err != nil || !r.allowed[u.Scheme+"://"+u.Host] {
				r.mu.RUnlock()
				return nil, errors.New("Сервер провайдера больше не разрешён владельцем установки.")
			}
			copy := m
			selected = &copy
			break
		}
	}
	r.mu.RUnlock()
	if selected == nil {
		return nil, errors.New("Сначала сохраните настройки провайдера, затем загрузите список моделей.")
	}
	endpoint, _ := url.Parse(selected.Endpoint)
	endpoint.Path = "/v1/models"
	req, _ := http.NewRequestWithContext(ctx, "GET", endpoint.String(), nil)
	if selected.APIKey != "" {
		req.Header.Set("Authorization", selected.AuthScheme+" "+selected.APIKey)
	}
	req.Header.Set("x-data-logging-enabled", "false")
	if selected.Folder != "" {
		req.Header.Set("OpenAI-Project", selected.Folder)
		req.Header.Set("x-project", selected.Folder)
	}
	client := http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("Не удалось загрузить каталог провайдера. Проверьте адрес и соединение.")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, errors.New("Провайдер отклонил загрузку каталога. Проверьте ключ и право просмотра моделей.")
	}
	var result struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil || json.Unmarshal(raw, &result) != nil {
		return nil, errors.New("Провайдер вернул некорректный каталог моделей.")
	}
	models := []string{}
	for _, m := range result.Data {
		if strings.HasPrefix(m.ID, "emb://") || (endpoint.Hostname() == "ai.api.cloud.yandex.net" && !strings.HasPrefix(m.ID, "gpt://")) {
			continue
		}
		models = append(models, m.ID)
	}
	slices.Sort(models)
	return models, nil
}
