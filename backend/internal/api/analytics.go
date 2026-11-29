package api

import (
	"context"
	"net/http"
	"strings"

	"postcode.energy/backend/internal/analytics"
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
}
