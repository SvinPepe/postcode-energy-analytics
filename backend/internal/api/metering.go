package api

import (
	"context"
	"fmt"
	"net/http"

	"postcode.energy/backend/internal/metering"
	"postcode.energy/backend/internal/registry"
)

func (s Server) meteringRoutes(mux *http.ServeMux, branch string) {
	mux.HandleFunc("GET "+branch+"/metering/resources", s.protect(registry.Read, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		return s.Usage.Resources(ctx, r.PathValue("branch"))
	}))
	mux.HandleFunc("POST "+branch+"/readings/import-report", s.protect(registry.Record, func(ctx context.Context, a registry.Actor, r *http.Request) (any, error) {
		res, err := s.Usage.ImportCSV(ctx, a.UserID, r.PathValue("branch"), r.Body)
		if err == nil {
			s.syncBranchClarifications(ctx, r.PathValue("branch"), a.UserID)
		}
		return res, err
	}))
	mux.HandleFunc("POST "+branch+"/meter-events", s.protect(registry.Record, func(ctx context.Context, a registry.Actor, r *http.Request) (any, error) {
		var input metering.CounterEvent
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		res, err := s.Usage.RecordEvent(ctx, a.UserID, r.PathValue("branch"), input)
		if err == nil {
			s.syncBranchClarifications(ctx, r.PathValue("branch"), a.UserID)
		}
		return res, err
	}))
	mux.HandleFunc("GET "+branch+"/metering/export", s.exportMetering)
}

func (s Server) exportMetering(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authorize(w, r, registry.Read, 2<<20); !ok {
		return
	}
	key := queryKey(r)
	q := r.URL.Query()
	kind, format := q.Get("kind"), q.Get("format")
	if (kind != "calculation" && kind != "readings") || (format != "csv" && format != "xlsx") {
		failure(w, metering.ErrInvalid)
		return
	}
	calc, err := s.Usage.Calculation(r.Context(), key)
	if err != nil {
		failure(w, err)
		return
	}
	data, media, err := calc.Export(kind, format)
	if err != nil {
		failure(w, err)
		return
	}
	w.Header().Set("Content-Type", media)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="metering-%s-%s.%s"`, kind, key.Period, format))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}
