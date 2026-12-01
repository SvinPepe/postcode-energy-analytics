package api

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"postcode.energy/backend/internal/analytics"
	"postcode.energy/backend/internal/assistant"
	"postcode.energy/backend/internal/metering"
	"postcode.energy/backend/internal/registry"
)

func (s Server) assistantRoutes(mux *http.ServeMux) {
	s.chatRoutes(mux)
	s.workspaceRoutes(mux)
	mux.HandleFunc("DELETE /api/v1/assistant/conversations", s.protect(registry.Read, func(_ context.Context, a registry.Actor, _ *http.Request) (any, error) {
		if s.Conversations != nil {
			if err := s.Conversations.ForgetOwner(a.UserID); err != nil {
				return nil, err
			}
		}
		return map[string]bool{"deleted": true}, nil
	}))
	mux.HandleFunc("DELETE /api/v1/assistant/conversations/{conversation}", s.protect(registry.Read, func(_ context.Context, a registry.Actor, r *http.Request) (any, error) {
		if s.Conversations != nil {
			if err := s.Conversations.Forget(r.PathValue("conversation"), a.UserID); err != nil {
				return nil, err
			}
		}
		return map[string]bool{"deleted": true}, nil
	}))
	mux.HandleFunc("GET /api/v1/assistant/models", s.protect(registry.Read, func(_ context.Context, a registry.Actor, _ *http.Request) (any, error) {
		if s.AIRuntime == nil {
			return s.Copilot.Models(), nil
		}
		models := s.AIRuntime.ServiceFor(a.Role).Models()
		preferred := s.AIRuntime.Policy().Defaults[a.Role]
		for i := range models {
			models[i].Default = models[i].ID == preferred
		}
		return models, nil
	}))
	mux.HandleFunc("POST /api/v1/branches/{branch}/assistant", s.assistantStream)
}
func (s Server) askAssistant(ctx context.Context, actor registry.Actor, r *http.Request) (any, error) {
	var p struct {
		Question       string               `json:"question"`
		Model          string               `json:"model"`
		ConversationID string               `json:"conversation_id"`
		Context        assistantPageContext `json:"context"`
	}
	if err := decode(r, &p); err != nil {
		return nil, err
	}
	p.Question = strings.TrimSpace(p.Question)
	if p.Question == "" || utf8.RuneCountInString(p.Question) > 1200 || len(p.Model) > 60 || len(p.ConversationID) > 36 {
		return nil, metering.ErrInvalid
	}
	k := queryKey(r)
	namedChat := r.PathValue("chat") != ""
	if namedChat {
		if _, err := s.getChat(actor, r); err != nil {
			return nil, err
		}
		if p.ConversationID != "" {
			return nil, metering.ErrInvalid
		}
		p.ConversationID = r.PathValue("chat")
		if !slices.Contains([]string{"Сеть", "Реестр", "Учёт", "Эксплуатация", "Аналитика", "Администрирование", ""}, p.Context.Section) {
			return nil, metering.ErrInvalid
		}
		k.BranchID = p.Context.BranchID
		k.ResourceID = p.Context.ResourceID
		k.Period = p.Context.Period
		if k.BranchID == "" && len(actor.BranchIDs) > 0 {
			k.BranchID = actor.BranchIDs[0]
		}
		if k.ResourceID == "" {
			k.ResourceID = "water"
		}
		if k.Period == "" {
			k.Period = time.Now().In(time.FixedZone("MSK", 3*60*60)).Format("2006-01")
		}
	}
	if _, err := time.Parse("2006-01", k.Period); err != nil || k.ResourceID == "" || len(k.ResourceID) > 80 {
		return nil, metering.ErrInvalid
	}
	pageIDs := actor.BranchIDs
	if namedChat {
		var err error
		pageIDs, err = s.assistantPageBranches(ctx, actor, p.Context, k.Period, k.ResourceID)
		if err != nil {
			return nil, err
		}
		if len(pageIDs) > 0 {
			k.BranchID = pageIDs[0]
		}
	}
	service := s.Copilot
	policy := assistant.DefaultPolicy()
	revision := int64(0)
	if s.AIRuntime != nil {
		policy = s.AIRuntime.Policy()
		revision = s.AIRuntime.Revision()
		service = s.AIRuntime.ServiceFor(actor.Role)
		if p.Model == "" {
			p.Model = policy.Defaults[actor.Role]
		}
	}
	if emit, ok := ctx.Value(assistantEventKey{}).(func(assistant.Event)); ok {
		service.Emit = emit
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(policy.TimeoutSeconds)*time.Second)
	defer cancel()
	requestID := uuid.NewString()
	permissions := func(a registry.Actor) string {
		ids := append([]string(nil), a.BranchIDs...)
		sort.Strings(ids)
		raw, _ := json.Marshal([]any{a.Role, ids})
		return string(raw)
	}
	initialPermissions := permissions(actor)
	// Always require explicit membership, including admins. This also prevents
	// stale model/tool results being returned after an administrator revokes access.
	check := func(ctx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		fresh, err := s.Registry.Actor(ctx, actor.UserID)
		if err != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || !fresh.Allows(registry.Read, k.BranchID) || !slices.Contains(fresh.BranchIDs, k.BranchID) || permissions(fresh) != initialPermissions || (s.AIRuntime != nil && s.AIRuntime.Revision() != revision) {
			return assistant.ErrAccess
		}
		actor = fresh
		return nil
	}
	read := func(ctx context.Context, name string, k metering.Key) (assistant.Source, error) {
		if err := check(ctx); err != nil {
			return assistant.Source{}, err
		}
		if !slices.Contains(actor.BranchIDs, k.BranchID) {
			return assistant.Source{}, assistant.ErrAccess
		}
		ctx = analytics.WithBranches(ctx, actor.BranchIDs)
		src := assistant.Source{ID: name, Key: name + ":" + k.BranchID + ":" + k.ResourceID + ":" + k.Period, Context: &assistant.SourceContext{BranchID: k.BranchID, ResourceID: k.ResourceID, Period: k.Period}}
		switch name {
		case "calculation":
			src.Title = "Расход, показания и тарифы"
			value, err := s.Usage.Calculation(ctx, k)
			if errors.Is(err, sql.ErrNoRows) {
				src.Data = map[string]string{"status": "unavailable", "reason": "Нет расчёта по выбранному ресурсу и месяцу"}
				break
			}
			if err != nil {
				return src, err
			}
			value.BranchID = "" // Provider needs quantities and traceability, not branch identity.
			src.Data = value
		case "alerts":
			src.Title = "Основания и ограничения"
			values, err := s.Insights.Alerts(ctx, k)
			if errors.Is(err, sql.ErrNoRows) {
				src.Data = []any{}
				break
			}
			if err != nil {
				return src, err
			}
			for i := range values {
				values[i].BranchID = ""
			}
			src.Data = values
		case "works":
			src.Title = "Работы и сроки"
			values, err := s.Works.List(ctx, k.BranchID)
			if err != nil {
				return src, err
			}
			// Do not send assignee names, contractor contacts, free-text results,
			// archive metadata or raw titles to an external model.
			rows := []map[string]any{}
			display := map[string]string{}
			counts := map[string]int{}
			for _, w := range values {
				display[w.ID] = w.Title
				counts[w.Status]++
				if len(rows) < 40 {
					rows = append(rows, map[string]any{"work_id": w.ID, "work_type": w.WorkType, "status": w.Status, "due_date": w.DueDate})
				}
			}
			src.Data = map[string]any{"branch_id": k.BranchID, "counts": counts, "total": len(values), "items": rows, "truncated": len(values) > len(rows), "scope": "Все работы указанного отделения; фильтр месяца применяется к расходу"}
			src.Display = display
		default:
			return src, metering.ErrInvalid
		}
		log.Printf("assistant request=%s tool=%s", requestID, name)
		return src, nil
	}
	broker := func(ctx context.Context, name string) (assistant.Source, error) { return read(ctx, name, k) }
	if err := check(ctx); err != nil {
		return nil, HTTPError{http.StatusForbidden, "Доступ изменился. Обновите список отделений."}
	}
	sessionHash := sha256.Sum256([]byte(r.Header.Get("Authorization")))
	encoded, _ := json.Marshal([]any{k, p.Model, initialPermissions, fmt.Sprintf("%x", sessionHash), revision})
	scope := fmt.Sprintf("%x", sha256.Sum256(encoded))
	if namedChat {
		scope = chatScope(actor)
	}
	conversationID := ""
	var history []assistant.Message
	if s.Conversations != nil {
		var err error
		conversationID, history, err = s.Conversations.Begin(p.ConversationID, actor.UserID, scope)
		if errors.Is(err, assistant.ErrConversation) {
			return nil, HTTPError{http.StatusConflict, "Диалог истёк или область доступа изменилась. Очистите диалог и повторите вопрос."}
		}
		if err != nil {
			return nil, HTTPError{http.StatusConflict, "Дождитесь завершения предыдущего вопроса."}
		}
	}
	released := false
	defer func() {
		if s.Conversations != nil && !released {
			s.Conversations.Finish(conversationID, actor.UserID, scope, "", "", false)
		}
	}()
	service.Tools = s.assistantTools(actor)
	service.Call = func(toolCtx context.Context, name string, arguments json.RawMessage) (assistant.Source, error) {
		if err := check(toolCtx); err != nil {
			return assistant.Source{}, err
		}
		if strings.HasPrefix(name, "prepare_") {
			src, err := s.proposeAssistantAction(toolCtx, actor, r, name, arguments)
			if errors.Is(err, metering.ErrInvalid) || errors.Is(err, metering.ErrConflict) {
				return assistant.Source{ID: name, Title: "Поля действия требуют уточнения", Data: map[string]string{"error": "Действие не подготовлено: проверь вид работы, срок, результат, текущий статус и доступного исполнителя; при нехватке данных уточни вопрос у пользователя."}}, nil
			}
			return src, err
		}
		var args struct {
			BranchID   string `json:"branch_id"`
			ResourceID string `json:"resource_id"`
			Period     string `json:"period"`
			Search     string `json:"search"`
		}
		if strictArguments(arguments, &args) != nil {
			return assistant.Source{}, metering.ErrInvalid
		}
		if len([]rune(args.Search)) > 120 || (args.Search != "" && name != "branches") {
			return assistant.Source{}, metering.ErrInvalid
		}
		selectedKey := k
		if args.BranchID != "" {
			selectedKey.BranchID = args.BranchID
		}
		if args.ResourceID != "" {
			selectedKey.ResourceID = args.ResourceID
		}
		if args.Period != "" {
			selectedKey.Period = args.Period
		}
		if !slices.Contains(actor.BranchIDs, selectedKey.BranchID) {
			return assistant.Source{}, assistant.ErrAccess
		}
		if _, err := time.Parse("2006-01", selectedKey.Period); err != nil || len(selectedKey.ResourceID) > 80 {
			return assistant.Source{}, metering.ErrInvalid
		}
		switch name {
		case "branches":
			ids := actor.BranchIDs
			if namedChat && p.Context.filtered() && args.Search == "" {
				ids = pageIDs
			}
			list, err := s.Registry.Branches(toolCtx, ids, registry.BranchFilter{})
			if args.Search != "" {
				list = searchAssistantBranches(list, args.Search)
			}
			return assistant.Source{ID: name, Title: "Доступные отделения", Data: list}, err
		case "network":
			ids := actor.BranchIDs
			if namedChat {
				ids = pageIDs
			}
			if args.BranchID != "" {
				ids = []string{args.BranchID}
			} else if namedChat && p.Context.BranchID != "" {
				ids = []string{p.Context.BranchID}
			}
			networkActor := actor
			networkActor.BranchIDs = ids
			resourceIDs := []string{selectedKey.ResourceID}
			if namedChat && p.Context.ResourceID == "" && args.ResourceID == "" {
				cat, err := s.Registry.Catalog(toolCtx)
				if err != nil {
					return assistant.Source{}, err
				}
				resourceIDs = nil
				for _, v := range cat.Resources {
					resourceIDs = append(resourceIDs, v.ID)
				}
			}
			if len(resourceIDs) > 1 {
				rows := []assistant.Source{}
				for _, id := range resourceIDs {
					usage, err := s.Usage.Usage(toolCtx, ids, id, selectedKey.Period)
					if err != nil {
						return assistant.Source{}, err
					}
					key := selectedKey
					key.ResourceID = id
					cards, err := s.networkAlerts(analytics.WithBranches(toolCtx, ids), networkActor, key)
					if err != nil {
						return assistant.Source{}, err
					}
					rows = append(rows, assistant.Source{ID: "network", Title: id, Data: map[string]any{"usage": usage, "alerts": cards}})
				}
				return assistant.Source{ID: name, Title: "Проверка всех ресурсов", Data: map[string]any{"resources": rows}}, nil
			}
			usage, err := s.Usage.Usage(toolCtx, ids, selectedKey.ResourceID, selectedKey.Period)
			if err != nil {
				return assistant.Source{}, err
			}
			cards, err := s.networkAlerts(analytics.WithBranches(toolCtx, ids), networkActor, selectedKey)
			return assistant.Source{ID: name, Title: "Проверка доступных отделений", Data: map[string]any{"usage": usage, "alerts": cards}}, err
		case "calculation", "alerts", "works":
			if namedChat && p.Context.filtered() && len(pageIDs) == 0 && args.BranchID == "" {
				return assistant.Source{ID: "branches", Title: "В выбранной области нет доступных объектов", Data: []registry.Branch{}}, nil
			}
			return read(toolCtx, name, selectedKey)
		default:
			return assistant.Source{}, metering.ErrInvalid
		}
	}
	catalog, err := s.Registry.Catalog(ctx)
	if err != nil {
		return nil, err
	}
	page := map[string]any{"branch_id": k.BranchID, "resource_id": k.ResourceID, "period": k.Period}
	if namedChat {
		page = map[string]any{"section": p.Context.Section, "branch_id": p.Context.BranchID, "resource_id": p.Context.ResourceID, "period": k.Period, "empty_branch_means": "все доступные отделения", "empty_resource_means": "все ресурсы"}
		page["region_id"] = p.Context.RegionID
		page["city_id"] = p.Context.CityID
		page["kind"] = p.Context.Kind
		page["object_count"] = len(pageIDs)
		if p.Context.filtered() {
			page["empty_branch_means"] = "объекты выбранной территории и типа в пределах прав пользователя"
		}
		if p.Context.BranchID == "" || p.Context.ResourceID == "" {
			service.FallbackTools = []string{"network"}
			broker = func(c context.Context, name string) (assistant.Source, error) {
				return service.Call(c, name, json.RawMessage(`{}`))
			}
		}
	}
	contextInfo, _ := json.Marshal(map[string]any{"today": time.Now().In(time.FixedZone("MSK", 3*60*60)).Format(time.DateOnly), "work_types": catalog.WorkTypes, "resources": catalog.Resources, "page": page, "branch_id": k.BranchID, "resource_id": k.ResourceID, "period": k.Period})
	history = append(history, assistant.Message{Role: "system", Content: "Серверный контекст: " + string(contextInfo)})
	reply, err := service.AskWithHistory(ctx, p.Model, p.Question, history, broker, check)
	if errors.Is(err, assistant.ErrAccess) {
		return nil, HTTPError{http.StatusForbidden, "Доступ изменился. Обновите список отделений."}
	}
	if errors.Is(err, assistant.ErrModel) {
		return nil, metering.ErrInvalid
	}
	if err != nil {
		return nil, err
	}
	reply.RequestID = requestID
	reply.ConversationID = conversationID
	if s.Conversations != nil {
		var err error
		if namedChat {
			err = s.Conversations.FinishChat(conversationID, actor.UserID, scope, p.Question, reply)
		} else {
			err = s.Conversations.Finish(conversationID, actor.UserID, scope, p.Question, reply.Answer, true)
		}
		if err != nil {
			return nil, err
		}
		released = true
	}
	log.Printf("assistant request=%s mode=%s sources=%d", requestID, reply.Mode, len(reply.Sources))
	return reply, nil
}
