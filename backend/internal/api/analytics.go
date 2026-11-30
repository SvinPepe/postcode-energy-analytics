package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"unicode/utf8"

	"postcode.energy/backend/internal/analytics"
	"postcode.energy/backend/internal/metering"
	"postcode.energy/backend/internal/registry"
)

func (s Server) analyticsRoutes(mux *http.ServeMux, root string) {
	mux.HandleFunc("GET "+root+"/analytics/overview", s.protect(registry.Read, func(ctx context.Context, actor registry.Actor, r *http.Request) (any, error) {
		q := r.URL.Query()
		query := analytics.OverviewQuery{Period: q.Get("period"), RegionID: q.Get("region_id")}
		if q.Has("resources") {
			query.Resources = []string{}
			if q.Get("resources") != "" {
				query.Resources = strings.Split(q.Get("resources"), ",")
			}
		}
		return s.Overview.Overview(ctx, actor.BranchIDs, query)
	}))
	mux.HandleFunc("POST "+root+"/branches/{branch}/alerts/recommendation", s.protect(registry.Explain, s.recommendation))
}

func (s Server) recommendation(ctx context.Context, actor registry.Actor, r *http.Request) (any, error) {
	var input *struct {
		Question json.RawMessage `json:"question"`
	}
	if err := decode(r, &input); err != nil {
		return nil, err
	}
	if input == nil {
		return nil, metering.ErrInvalid
	}
	var question string
	if len(input.Question) > 0 && (input.Question[0] != '"' || json.Unmarshal(input.Question, &question) != nil) {
		return nil, metering.ErrInvalid
	}
	if utf8.RuneCountInString(question) > 500 {
		return nil, metering.ErrInvalid
	}
	cards, err := s.Insights.Alerts(ctx, queryKey(r))
	if err != nil {
		return nil, err
	}
	if len(cards) == 0 {
		return nil, sql.ErrNoRows
	}
	reply := s.Assistant.Recommend(ctx, cards[0], strings.TrimSpace(question))
	fresh, err := s.Registry.Actor(ctx, actor.UserID)
	if err != nil || !fresh.Allows(registry.Explain, r.PathValue("branch")) {
		return nil, HTTPError{http.StatusForbidden, "Доступ изменился. Обновите список отделений."}
	}
	return reply, nil
}
