package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"postcode.energy/backend/internal/registry"
)

// Named chats belong to an account with its current permissions, not a page,
// selected model or browser token. Every request and tool still reauthorizes.
func chatScope(a registry.Actor) string {
	ids := append([]string(nil), a.BranchIDs...)
	sort.Strings(ids)
	raw, _ := json.Marshal([]any{"chat-v1", a.UserID, a.Role, ids})
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}
func (s Server) chatRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/assistant/chats", s.protect(registry.Read, func(_ context.Context, a registry.Actor, _ *http.Request) (any, error) {
		if s.Conversations == nil {
			return nil, HTTPError{503, "История чатов недоступна"}
		}
		return s.Conversations.Chats(a.UserID, chatScope(a)), nil
	}))
	mux.HandleFunc("POST /api/v1/assistant/chats", s.protect(registry.Read, func(_ context.Context, a registry.Actor, _ *http.Request) (any, error) {
		if s.Conversations == nil {
			return nil, HTTPError{503, "История чатов недоступна"}
		}
		if err := s.Conversations.Prune(); err != nil {
			return nil, err
		}
		c, err := s.Conversations.CreateChat(a.UserID, chatScope(a))
		if err != nil {
			return nil, HTTPError{409, "Не удалось создать чат. Удалите старый чат или повторите позже."}
		}
		return c, nil
	}))
	mux.HandleFunc("GET /api/v1/assistant/chats/{chat}", s.protect(registry.Read, func(_ context.Context, a registry.Actor, r *http.Request) (any, error) { return s.getChat(a, r) }))
	mux.HandleFunc("PATCH /api/v1/assistant/chats/{chat}", s.protect(registry.Read, func(_ context.Context, a registry.Actor, r *http.Request) (any, error) {
		if _, err := s.getChat(a, r); err != nil {
			return nil, err
		}
		var p struct {
			Title string `json:"title"`
		}
		if err := decode(r, &p); err != nil {
			return nil, err
		}
		if strings.TrimSpace(p.Title) == "" || len([]rune(p.Title)) > 80 {
			return nil, HTTPError{400, "Название должно содержать от 1 до 80 символов"}
		}
		if err := s.Conversations.RenameChat(r.PathValue("chat"), a.UserID, chatScope(a), p.Title); err != nil {
			return nil, HTTPError{409, "Дождитесь завершения ответа"}
		}
		return s.getChat(a, r)
	}))
	mux.HandleFunc("DELETE /api/v1/assistant/chats/{chat}", s.protect(registry.Read, func(_ context.Context, a registry.Actor, r *http.Request) (any, error) {
		if _, err := s.getChat(a, r); err != nil {
			return nil, err
		}
		if err := s.Conversations.Forget(r.PathValue("chat"), a.UserID); err != nil {
			return nil, err
		}
		return map[string]bool{"deleted": true}, nil
	}))
	mux.HandleFunc("POST /api/v1/assistant/chats/{chat}/messages", s.assistantStream)
}
func (s Server) getChat(a registry.Actor, r *http.Request) (any, error) {
	if s.Conversations == nil {
		return nil, HTTPError{503, "История чатов недоступна"}
	}
	c, err := s.Conversations.Chat(r.PathValue("chat"), a.UserID, chatScope(a))
	if err != nil {
		return nil, HTTPError{404, "Чат недоступен или срок хранения истёк"}
	}
	return c, nil
}
