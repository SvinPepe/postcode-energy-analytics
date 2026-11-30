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
	mux.HandleFunc("DELETE /api/v1/assistant/conversations/{conversation}", s.protect(registry.Read, func(_ context.Context, a registry.Actor, r *http.Request) (any, error) {
		if s.Conversations != nil {
			s.Conversations.Forget(r.PathValue("conversation"), a.UserID)
		}
		return map[string]bool{"deleted": true}, nil
	}))
	mux.HandleFunc("GET /api/v1/assistant/models", s.protect(registry.Read, func(context.Context, registry.Actor, *http.Request) (any, error) { return s.Copilot.Models(), nil }))
	mux.HandleFunc("POST /api/v1/branches/{branch}/assistant", s.protect(registry.Read, s.askAssistant))
}
func (s Server) askAssistant(ctx context.Context, actor registry.Actor, r *http.Request) (any, error) {
	var p struct {
		Question       string `json:"question"`
		Model          string `json:"model"`
		ConversationID string `json:"conversation_id"`
	}
	if err := decode(r, &p); err != nil {
		return nil, err
	}
	p.Question = strings.TrimSpace(p.Question)
	if p.Question == "" || utf8.RuneCountInString(p.Question) > 1200 || len(p.Model) > 60 || len(p.ConversationID) > 36 {
		return nil, metering.ErrInvalid
	}
	k := queryKey(r)
	if _, err := time.Parse("2006-01", k.Period); err != nil || k.ResourceID == "" || len(k.ResourceID) > 80 {
		return nil, metering.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 24*time.Second)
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
		fresh, err := s.Registry.Actor(ctx, actor.UserID)
		if err != nil || !fresh.Allows(registry.Read, k.BranchID) || !slices.Contains(fresh.BranchIDs, k.BranchID) || permissions(fresh) != initialPermissions {
			return assistant.ErrAccess
		}
		actor = fresh
		return nil
	}
	broker := func(ctx context.Context, name string) (assistant.Source, error) {
		if err := check(ctx); err != nil {
			return assistant.Source{}, err
		}
		ctx = analytics.WithBranches(ctx, actor.BranchIDs)
		src := assistant.Source{ID: name}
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
			counts := map[string]int{}
			for _, w := range values {
				counts[w.Status]++
				if len(rows) < 40 {
					rows = append(rows, map[string]any{"work_id": w.ID, "work_type": w.WorkType, "status": w.Status, "due_date": w.DueDate})
				}
			}
			src.Data = map[string]any{"counts": counts, "total": len(values), "items": rows, "truncated": len(values) > len(rows), "scope": "Все работы выбранного отделения; фильтр месяца применяется к расходу"}
		default:
			return src, metering.ErrInvalid
		}
		log.Printf("assistant request=%s tool=%s", requestID, name)
		return src, nil
	}
	if err := check(ctx); err != nil {
		return nil, HTTPError{http.StatusForbidden, "Доступ изменился. Обновите список отделений."}
	}
	sessionHash := sha256.Sum256([]byte(r.Header.Get("Authorization")))
	encoded, _ := json.Marshal([]any{k, p.Model, initialPermissions, fmt.Sprintf("%x", sessionHash)})
	scope := fmt.Sprintf("%x", sha256.Sum256(encoded))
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
	reply, err := s.Copilot.AskWithHistory(ctx, p.Model, p.Question, history, broker, check)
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
		s.Conversations.Finish(conversationID, actor.UserID, scope, p.Question, reply.Answer, true)
		released = true
	}
	log.Printf("assistant request=%s mode=%s sources=%d", requestID, reply.Mode, len(reply.Sources))
	return reply, nil
}
