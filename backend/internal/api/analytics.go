package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"postcode.energy/backend/internal/analytics"
	"postcode.energy/backend/internal/assistant"
	"postcode.energy/backend/internal/metering"
	"postcode.energy/backend/internal/registry"
)

func (s Server) analyticsRoutes(mux *http.ServeMux, root string) {
	if s.Efficiency != nil {
		mux.HandleFunc("GET "+root+"/branches/{branch}/efficiency", s.protect(registry.Read, func(ctx context.Context, actor registry.Actor, r *http.Request) (any, error) {
			return s.Efficiency.Efficiency(ctx, actor.BranchIDs, queryKey(r))
		}))
		mux.HandleFunc("GET "+root+"/analytics/electricity-deviations", s.protect(registry.Read, func(ctx context.Context, actor registry.Actor, r *http.Request) (any, error) {
			return s.Efficiency.ElectricityDeviations(ctx, actor.BranchIDs, r.URL.Query().Get("period"))
		}))
		mux.HandleFunc("GET "+root+"/analytics/resource-rating", s.protect(registry.Read, func(ctx context.Context, actor registry.Actor, r *http.Request) (any, error) {
			return s.Efficiency.ResourceRating(ctx, actor.BranchIDs, r.URL.Query().Get("period"))
		}))
	}
	if s.Network != nil {
		mux.HandleFunc("GET "+root+"/analytics/network/tiles/{z}/{x}/{y}", s.networkTile)
		mux.HandleFunc("GET "+root+"/analytics/network", s.protect(registry.Read, func(ctx context.Context, actor registry.Actor, r *http.Request) (any, error) {
			q := r.URL.Query()
			return s.Network.Network(ctx, actor.BranchIDs, analytics.NetworkQuery{
				Period: q.Get("period"), RegionID: q.Get("region_id"), CityID: q.Get("city_id"),
				Kind: q.Get("kind"), ResourceID: q.Get("resource_id"), Level: q.Get("level"),
			})
		}))
	}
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
	mux.HandleFunc("GET "+root+"/analytics/report-261fz", s.exportReport261)
	mux.HandleFunc("POST "+root+"/branches/{branch}/alerts/recommendation", s.protect(registry.Explain, s.recommendation))
}

func (s Server) exportReport261(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.authorize(w, r, registry.Read, 2<<20)
	if !ok {
		return
	}
	q := r.URL.Query()
	period := q.Get("period")
	regionID := q.Get("region_id")
	section := q.Get("section")
	format := q.Get("format")
	if format == "" {
		format = "xlsx"
	}
	if format != "xlsx" && format != "csv" {
		failure(w, metering.ErrInvalid)
		return
	}
	if section != "" && section != "all" && section != "summary" && section != "consumption" && section != "works" {
		failure(w, metering.ErrInvalid)
		return
	}
	if s.Overview == nil {
		failure(w, HTTPError{http.StatusServiceUnavailable, "Сервис аналитики недоступен"})
		return
	}
	ctx := analytics.WithBranches(r.Context(), actor.BranchIDs)
	overview, err := s.Overview.Overview(ctx, actor.BranchIDs, analytics.OverviewQuery{
		Period:   period,
		RegionID: regionID,
	})
	if err != nil {
		failure(w, err)
		return
	}
	var electricity map[string]analytics.ElectricityDeviation
	if s.Efficiency != nil && len(overview.Rows) > 0 {
		ids := make([]string, 0, len(overview.Rows))
		for _, row := range overview.Rows {
			ids = append(ids, row.ID)
		}
		electricity, err = s.Efficiency.ElectricityDeviations(ctx, ids, period)
		if err != nil {
			failure(w, err)
			return
		}
	}
	var reportWorks []analytics.Report261Work
	if s.Works != nil {
		works, err := s.Works.ListBranches(ctx, actor.BranchIDs)
		if err != nil {
			failure(w, err)
			return
		}
		reportWorks = make([]analytics.Report261Work, 0, len(works))
		for _, work := range works {
			item := analytics.Report261Work{
				ID:             work.ID,
				BranchID:       work.BranchID,
				Title:          work.Title,
				Status:         work.Status,
				Result:         work.Result,
				ResourceID:     work.Basis.ResourceID,
				Period:         work.Basis.Period,
				Recommendation: work.Basis.Recommendation,
			}
			if work.WorkType != nil {
				item.WorkType = *work.WorkType
			}
			if work.DueDate != nil {
				item.DueDate = *work.DueDate
			}
			if work.CompletedOn != nil {
				item.CompletedOn = *work.CompletedOn
			}
			if work.Basis.Priority != nil {
				item.Priority = *work.Basis.Priority
			}
			if work.Basis.Effect != nil {
				item.EffectRub = work.Basis.Effect.Amount
				item.EffectAssumption = work.Basis.Effect.Assumption
			}
			reportWorks = append(reportWorks, item)
		}
	}
	workTypes := map[string]string{}
	if s.Registry != nil {
		if catalog, err := s.Registry.Catalog(ctx); err == nil {
			for _, wt := range catalog.WorkTypes {
				workTypes[wt.ID] = wt.Name
			}
		}
	}
	data, media, err := analytics.ExportReport261(overview, electricity, reportWorks, workTypes, section, format)
	if err != nil {
		failure(w, err)
		return
	}
	suffix := ""
	if format == "csv" && (section == "works" || section == "summary") {
		suffix = "-" + section
	}
	w.Header().Set("Content-Type", media)
	w.Header().Set("Content-Disposition", `attachment; filename="report-261fz-`+overview.Period+suffix+`.`+format+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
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
	if s.AIRuntime != nil {
		// The card button uses the same role policy and provider settings as the
		// side panel. Disabling a model must disable both entry points.
		model := s.AIRuntime.Policy().Defaults[actor.Role]
		if model == "" || model == "local" {
			return analytics.Recommendation{Answer: cards[0].Recommendation, Source: "rules"}, nil
		}
		if strings.TrimSpace(question) == "" {
			question = "Объясни текущее отклонение и предложи, что проверить сначала."
		}
		raw, _ := json.Marshal(map[string]string{"question": question, "model": model})
		request := r.Clone(ctx)
		request.Body = io.NopCloser(bytes.NewReader(raw))
		request.ContentLength = int64(len(raw))
		server := s
		server.Conversations = nil
		result, err := server.askAssistant(ctx, actor, request)
		if err != nil {
			return nil, err
		}
		reply := result.(assistant.Reply)
		if reply.Mode == "llm" {
			return analytics.Recommendation{Answer: reply.Answer, Source: "llm"}, nil
		}
		return analytics.Recommendation{Answer: cards[0].Recommendation, Source: "rules"}, nil
	}
	reply := s.Assistant.Recommend(ctx, cards[0], strings.TrimSpace(question))
	fresh, err := s.Registry.Actor(ctx, actor.UserID)
	if err != nil || !fresh.Allows(registry.Explain, r.PathValue("branch")) {
		return nil, HTTPError{http.StatusForbidden, "Доступ изменился. Обновите список объектов."}
	}
	return reply, nil
}
