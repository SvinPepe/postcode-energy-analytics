package api

import (
	"context"
	"net/http"

	"postcode.energy/backend/internal/metering"
	"postcode.energy/backend/internal/registry"
)

func (s Server) adminRoutes(mux *http.ServeMux, root string) {
	const admin = registry.Administer
	mux.HandleFunc("GET "+root+"/users", s.protect(admin, func(ctx context.Context, _ registry.Actor, _ *http.Request) (any, error) {
		return s.Admin.AdminUsers(ctx)
	}))
	mux.HandleFunc("PUT "+root+"/users/{user}/branch-access", s.protect(admin, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		var input struct {
			Branches []string `json:"branch_ids"`
		}
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return s.Admin.SetBranchAccess(ctx, r.PathValue("user"), input.Branches)
	}))
	mux.HandleFunc("GET "+root+"/branches/{branch}", s.protect(admin, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		return s.Admin.AdminBranch(ctx, r.PathValue("branch"))
	}))
	mux.HandleFunc("POST "+root+"/branches", s.protectStatus(admin, http.StatusCreated, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		var input registry.AdminBranch
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return s.Admin.SaveBranch(ctx, input.ID, input.BranchInput, true)
	}))
	mux.HandleFunc("PUT "+root+"/branches/{branch}", s.protect(admin, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		var input registry.BranchInput
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return s.Admin.SaveBranch(ctx, r.PathValue("branch"), input, false)
	}))
	mux.HandleFunc("POST "+root+"/branches/{branch}/meters", s.protectStatus(admin, http.StatusCreated, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		var input metering.MeterInput
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return s.Meters.RegisterMeter(ctx, r.PathValue("branch"), input)
	}))
	mux.HandleFunc("POST "+root+"/catalog/{kind}", s.protectStatus(admin, http.StatusCreated, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		var input struct {
			ID string `json:"id"`
			registry.CatalogInput
		}
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return s.Admin.SaveCatalogEntry(ctx, r.PathValue("kind"), input.ID, input.CatalogInput, true)
	}))
	mux.HandleFunc("PUT "+root+"/catalog/{kind}/{id}", s.protect(admin, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		var input registry.CatalogInput
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return s.Admin.SaveCatalogEntry(ctx, r.PathValue("kind"), r.PathValue("id"), input, false)
	}))
	mux.HandleFunc("GET "+root+"/tariffs", s.protect(admin, func(ctx context.Context, _ registry.Actor, _ *http.Request) (any, error) {
		return s.Tariffs.AdminTariffs(ctx)
	}))
	mux.HandleFunc("POST "+root+"/tariffs", s.protectStatus(admin, http.StatusCreated, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		var input struct {
			ID string `json:"tariff_id"`
			metering.TariffInput
		}
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return s.Tariffs.SaveTariff(ctx, input.ID, input.TariffInput, true)
	}))
	mux.HandleFunc("PUT "+root+"/tariffs/{tariff}", s.protect(admin, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		var input metering.TariffInput
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return s.Tariffs.SaveTariff(ctx, r.PathValue("tariff"), input, false)
	}))
}
