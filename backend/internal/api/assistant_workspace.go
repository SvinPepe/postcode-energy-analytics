package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"postcode.energy/backend/internal/assistant"
	"postcode.energy/backend/internal/metering"
	"postcode.energy/backend/internal/operations"
	"postcode.energy/backend/internal/registry"
)

type assistantEventKey struct{}

func assistantAuthority(a registry.Actor, r *http.Request) string {
	ids := append([]string(nil), a.BranchIDs...)
	sort.Strings(ids)
	raw, _ := json.Marshal([]any{a.UserID, a.Role, ids, r.Header.Get("Authorization")})
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}
func (s Server) workspaceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/assistant", s.protect(registry.Administer, func(context.Context, registry.Actor, *http.Request) (any, error) {
		if s.AIRuntime == nil {
			return nil, HTTPError{503, "Настройки ИИ недоступны"}
		}
		return s.AIRuntime.Settings(), nil
	}))
	mux.HandleFunc("PUT /api/v1/admin/assistant", s.protect(registry.Administer, func(ctx context.Context, a registry.Actor, r *http.Request) (any, error) {
		if s.AIRuntime == nil {
			return nil, HTTPError{503, "Настройки ИИ недоступны"}
		}
		var p assistant.Settings
		if err := decode(r, &p); err != nil {
			return nil, err
		}
		if err := s.AIRuntime.Save(p); err != nil {
			return nil, HTTPError{400, err.Error()}
		}
		log.Printf("assistant settings actor=%s revision=%d", a.UserID, s.AIRuntime.Revision())
		return s.AIRuntime.Settings(), nil
	}))
	mux.HandleFunc("GET /api/v1/admin/assistant/catalog/{model}", s.protect(registry.Administer, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		if s.AIRuntime == nil {
			return nil, HTTPError{503, "Настройки ИИ недоступны"}
		}
		result, err := s.AIRuntime.Catalog(ctx, r.PathValue("model"))
		if err != nil {
			return nil, HTTPError{400, err.Error()}
		}
		return result, nil
	}))
	mux.HandleFunc("GET /api/v1/assistant/actions", s.protect(registry.Read, func(_ context.Context, a registry.Actor, r *http.Request) (any, error) {
		if s.AIActions == nil {
			return []assistant.Action{}, nil
		}
		return s.AIActions.List(a.UserID, assistantAuthority(a, r)), nil
	}))
	mux.HandleFunc("POST /api/v1/assistant/actions/{action}/confirm", s.protect(registry.Read, s.confirmAssistantAction))
}
func (s Server) assistantStream(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.authorize(w, r, registry.Read, 2<<20)
	if !ok {
		return
	}
	if r.URL.Query().Get("stream") != "1" {
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(190 * time.Second))
		result, err := s.askAssistant(r.Context(), actor, r)
		if err != nil {
			failure(w, err)
			return
		}
		respond(w, 200, result)
		return
	}
	// HTTP/1 may close an unread request body on the first response flush.
	// Consume the bounded body before opening SSE, then decode from memory.
	body, err := io.ReadAll(r.Body)
	if err != nil {
		failure(w, err)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(w)
	_ = controller.SetWriteDeadline(time.Time{})
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	emit := func(event assistant.Event) {
		raw, err := json.Marshal(event)
		if err != nil {
			return
		}
		if _, err = fmt.Fprintf(w, "data: %s\n\n", raw); err != nil {
			cancel()
			return
		}
		if err = controller.Flush(); err != nil {
			cancel()
		}
	}
	emit(assistant.Event{Type: "status", Text: "Проверяю доступ и контекст"})
	result, err := s.askAssistant(context.WithValue(ctx, assistantEventKey{}, emit), actor, r)
	if err != nil {
		message := "Не удалось получить ответ"
		if errors.Is(err, metering.ErrInvalid) {
			message = "Проверьте вопрос, модель, ресурс и месяц"
		}
		if errors.Is(err, context.DeadlineExceeded) {
			message = "Время запроса истекло. Повторите вопрос."
		}
		var he HTTPError
		if errors.As(err, &he) {
			message = he.Message
		}
		emit(assistant.Event{Type: "error", Text: message})
		return
	}
	emit(assistant.Event{Type: "done", Data: result})
}
func (s Server) assistantTools(a registry.Actor) []any {
	tools := assistant.ReadTools()
	for _, tool := range tools {
		f := tool.(map[string]any)["function"].(map[string]any)
		f["parameters"] = map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{"branch_id": map[string]any{"type": "string", "enum": a.BranchIDs}, "resource_id": map[string]any{"type": "string", "maxLength": 80}, "period": map[string]any{"type": "string", "pattern": `^\d{4}-\d{2}$`}}}
	}
	for _, name := range []string{"branches", "network"} {
		description := "Найти доступный объект и его идентификатор. Необязательный search ищет слова по названию, адресу и коду в пределах прав пользователя. Для вопроса о названном объекте сначала используй search; при неоднозначности уточни объект."
		if name == "network" {
			description = "Расход и отклонения доступных отделений. Необязательные branch_id, resource_id и period меняют область проверки. Если на странице нет выбранного ресурса, проверяются все ресурсы; без отделения — все доступные. Используй для общего обзора."
		}
		properties := map[string]any{}
		if name == "branches" {
			properties = map[string]any{"search": map[string]any{"type": "string", "maxLength": 120}}
		}
		if name == "network" {
			properties = map[string]any{"branch_id": map[string]any{"type": "string", "enum": a.BranchIDs}, "resource_id": map[string]any{"type": "string", "maxLength": 80}, "period": map[string]any{"type": "string", "pattern": `^\d{4}-\d{2}$`}}
		}
		tools = append(tools, map[string]any{"type": "function", "function": map[string]any{"name": name, "description": description, "parameters": map[string]any{"type": "object", "properties": properties, "additionalProperties": false}}})
	}
	allowed := s.AIActions != nil && s.AIRuntime != nil && slices.Contains(s.AIRuntime.Policy().ActionRoles, a.Role)
	if !allowed {
		return tools
	}
	branch := map[string]any{"type": "string", "enum": a.BranchIDs}
	add := func(name, description string, properties map[string]any, required []string) {
		properties["branch_id"] = branch
		tools = append(tools, map[string]any{"type": "function", "function": map[string]any{"name": name, "description": description, "parameters": map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}}})
	}
	text := func(max int) any { return map[string]any{"type": "string", "maxLength": max} }
	if a.Allows(registry.PlanWork, "") {
		add("prepare_work", "Подготовить плановую работу. Данные не записываются до подтверждения пользователем. Не выдумывай исполнителя, срок или вид работ: уточни у пользователя при нехватке данных.", map[string]any{"title": text(500), "work_type": text(80), "due_date": map[string]any{"type": "string", "format": "date"}, "assignee": text(200), "contractor_id": text(100)}, []string{"title", "work_type", "due_date"})
	}
	if a.Role == "operations" {
		add("prepare_transition", "Подготовить переход статуса существующей работы. Завершение допустимо только если пользователь сообщил, что работа выполнена, и дал результат. Не считай физические работы выполненными на основании расчёта.", map[string]any{"work_id": text(36), "status": map[string]any{"type": "string", "enum": []string{"in_progress", "completed", "cancelled"}}, "result": text(4000)}, []string{"work_id", "status"})
		add("prepare_assignment", "Подготовить назначение сотрудника/бригады и срока существующей работы. Требует подтверждения.", map[string]any{"work_id": text(36), "assignee": text(200), "due_date": map[string]any{"type": "string", "format": "date"}}, []string{"work_id", "assignee", "due_date"})
	}
	return tools
}
func strictArguments(raw json.RawMessage, target any) error {
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return metering.ErrInvalid
	}
	return nil
}

type assistantInput struct {
	BranchID     string `json:"branch_id"`
	WorkID       string `json:"work_id"`
	Title        string `json:"title"`
	WorkType     string `json:"work_type"`
	DueDate      string `json:"due_date"`
	Assignee     string `json:"assignee"`
	ContractorID string `json:"contractor_id"`
	Status       string `json:"status"`
	Result       string `json:"result"`
}

func (s Server) proposeAssistantAction(ctx context.Context, a registry.Actor, r *http.Request, name string, raw json.RawMessage) (assistant.Source, error) {
	src := assistant.Source{ID: name, Title: "Подготовлено для проверки"}
	if s.AIActions == nil || s.AIRuntime == nil || !slices.Contains(s.AIRuntime.Policy().ActionRoles, a.Role) {
		return src, HTTPError{403, "Подготовка действий недоступна для этой роли"}
	}
	var p assistantInput
	if err := strictArguments(raw, &p); err != nil {
		return src, err
	}
	p.Title = strings.TrimSpace(p.Title)
	p.Assignee = strings.TrimSpace(p.Assignee)
	p.Result = strings.TrimSpace(p.Result)
	if p.BranchID == "" {
		p.BranchID = r.PathValue("branch")
	}
	if !slices.Contains(a.BranchIDs, p.BranchID) {
		return src, HTTPError{403, "Нет доступа к отделению"}
	}
	draft := assistant.Action{Owner: a.UserID, Authority: assistantAuthority(a, r), Kind: name, BranchID: p.BranchID, WorkID: p.WorkID, Title: p.Title}
	if name == "prepare_work" {
		canAssignLocal := a.Role == "branch_manager" && operations.IsBranchLocalType(p.WorkType) && p.ContractorID == ""
		if !a.Allows(registry.PlanWork, p.BranchID) || (a.Role != "operations" && p.Assignee != "" && !canAssignLocal) {
			return src, HTTPError{403, "Нет права планирования или назначения"}
		}
		if strings.TrimSpace(p.Title) == "" || utf8.RuneCountInString(p.Title) > 500 || utf8.RuneCountInString(p.Assignee) > 200 {
			return src, metering.ErrInvalid
		}
		if _, err := time.Parse(time.DateOnly, p.DueDate); err != nil {
			return src, metering.ErrInvalid
		}
		catalog, err := s.Registry.Catalog(ctx)
		if err != nil {
			return src, err
		}
		valid := false
		for _, kind := range catalog.WorkTypes {
			if kind.ID == p.WorkType {
				valid = true
			}
		}
		if !valid {
			return src, metering.ErrInvalid
		}
		if p.ContractorID != "" {
			planner, ok := s.Works.(operations.Planner)
			if !ok {
				return src, metering.ErrInvalid
			}
			contractors, err := planner.Contractors(ctx, []string{p.BranchID})
			if err != nil {
				return src, err
			}
			valid = false
			for _, contractor := range contractors {
				if contractor.ID == p.ContractorID && contractor.WorkType == p.WorkType {
					valid = true
				}
			}
			if !valid {
				return src, metering.ErrInvalid
			}
		}
		input := operations.PlanInput{Title: p.Title, WorkType: p.WorkType, DueDate: p.DueDate, Assignee: p.Assignee, ContractorID: p.ContractorID}
		draft.Input, _ = json.Marshal(input)
	} else {
		if !a.Allows(registry.Assign, p.BranchID) {
			return src, HTTPError{403, "Назначение и статусы доступны эксплуатации"}
		}
		w, err := s.Works.Get(ctx, p.BranchID, p.WorkID)
		if err != nil {
			return src, err
		}
		draft.Title = w.Title
		if draft.Title == "" {
			draft.Title = "Проверка расхода"
		}
		draft.Before, _ = json.Marshal(w)
		switch name {
		case "prepare_transition":
			valid := (w.Status == "requested" && p.Status == "cancelled") || (w.Status == "assigned" && (p.Status == "in_progress" || p.Status == "cancelled")) || (w.Status == "in_progress" && (p.Status == "completed" || p.Status == "cancelled"))
			if !valid || utf8.RuneCountInString(p.Result) > 4000 || ((p.Status == "completed" || p.Status == "cancelled") && strings.TrimSpace(p.Result) == "") {
				return src, metering.ErrInvalid
			}
			draft.Input, _ = json.Marshal(operations.TransitionInput{From: w.Status, Status: p.Status, Result: p.Result})
		case "prepare_assignment":
			if w.Status != "requested" && w.Status != "assigned" {
				return src, metering.ErrConflict
			}
			if strings.TrimSpace(p.Assignee) == "" || utf8.RuneCountInString(p.Assignee) > 200 {
				return src, metering.ErrInvalid
			}
			if _, err := time.Parse(time.DateOnly, p.DueDate); err != nil {
				return src, metering.ErrInvalid
			}
			draft.Input, _ = json.Marshal(map[string]string{"assignee": p.Assignee, "due_date": p.DueDate})
		default:
			return src, metering.ErrInvalid
		}
	}
	prepared, err := s.AIActions.Propose(draft)
	if err != nil {
		return src, err
	}
	src.Data = prepared
	return src, nil
}
func (s Server) confirmAssistantAction(ctx context.Context, a registry.Actor, r *http.Request) (any, error) {
	if s.AIActions == nil || s.AIRuntime == nil || !slices.Contains(s.AIRuntime.Policy().ActionRoles, a.Role) {
		return nil, HTTPError{403, "Действия помощника отключены для роли"}
	}
	draft, err := s.AIActions.Claim(r.PathValue("action"), a.UserID, assistantAuthority(a, r))
	if errors.Is(err, assistant.ErrAccess) {
		return nil, HTTPError{403, "Нет доступа к предложенному действию"}
	}
	if err != nil {
		return nil, HTTPError{409, "Действие выполняется или срок подтверждения истёк"}
	}
	if !slices.Contains(a.BranchIDs, draft.BranchID) {
		s.AIActions.Finish(draft.ID, a.UserID, nil, assistant.ErrAccess)
		return nil, HTTPError{403, "Нет доступа к отделению"}
	}
	if draft.Status == "applied" {
		return draft, nil
	}
	var result operations.Work
	apply := func() error {
		if draft.Kind == "prepare_work" {
			var input operations.PlanInput
			if json.Unmarshal(draft.Input, &input) != nil {
				return metering.ErrInvalid
			}
			if !a.Allows(registry.PlanWork, draft.BranchID) || (a.Role != "operations" && input.Assignee != "") {
				return HTTPError{403, "Нет права планирования"}
			}
			service, ok := s.Works.(interface {
				PlanOnce(context.Context, string, string, operations.PlanInput) (operations.Work, error)
			})
			if !ok {
				return errors.New("assistant planning unavailable")
			}
			result, err = service.PlanOnce(ctx, draft.BranchID, draft.ID, input)
			return err
		}
		if !a.Allows(registry.Assign, draft.BranchID) {
			return HTTPError{403, "Нет права изменения работы"}
		}
		current, e := s.Works.Get(ctx, draft.BranchID, draft.WorkID)
		if e != nil {
			return e
		}
		var before operations.Work
		if json.Unmarshal(draft.Before, &before) != nil {
			return metering.ErrInvalid
		}
		if draft.Kind == "prepare_transition" {
			var p operations.TransitionInput
			json.Unmarshal(draft.Input, &p)
			if current.Status == p.Status && current.Result == p.Result {
				result = current
				return nil
			}
			planner, ok := s.Works.(interface {
				TransitionIf(context.Context, string, string, operations.TransitionInput, operations.Work) (operations.Work, error)
			})
			if !ok {
				return errors.New("planner unavailable")
			}
			result, err = planner.TransitionIf(ctx, draft.BranchID, draft.WorkID, p, before)
			return err
		}
		if draft.Kind == "prepare_assignment" {
			var p struct {
				Assignee string `json:"assignee"`
				DueDate  string `json:"due_date"`
			}
			json.Unmarshal(draft.Input, &p)
			if current.Assignee != nil && current.DueDate != nil && *current.Assignee == p.Assignee && *current.DueDate == p.DueDate && current.Status == "assigned" {
				result = current
				return nil
			}
			equal := func(x, y *string) bool { return (x == nil && y == nil) || (x != nil && y != nil && *x == *y) }
			if current.Status != before.Status || !equal(current.Assignee, before.Assignee) || !equal(current.DueDate, before.DueDate) {
				return metering.ErrConflict
			}
			assigner, ok := s.Works.(interface {
				AssignIf(context.Context, string, string, string, string, operations.Work) (operations.Work, error)
			})
			if !ok {
				return errors.New("conditional assignment unavailable")
			}
			result, err = assigner.AssignIf(ctx, draft.BranchID, draft.WorkID, p.Assignee, p.DueDate, before)
			return err
		}
		return metering.ErrInvalid
	}
	applyErr := apply()
	saved, saveErr := s.AIActions.Finish(draft.ID, a.UserID, result, applyErr)
	if applyErr != nil {
		return nil, applyErr
	}
	if saveErr != nil {
		return nil, saveErr
	}
	log.Printf("assistant action=%s actor=%s kind=%s status=applied", draft.ID, a.UserID, draft.Kind)
	return saved, nil
}
