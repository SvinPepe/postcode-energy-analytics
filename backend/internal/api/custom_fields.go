package api

import (
	"context"
	"encoding/json"
	"net/http"

	"postcode.energy/backend/internal/registry"
)

func (s Server) fieldRoutes(mux *http.ServeMux) {
	if s.Fields == nil {
		return
	}
	mux.HandleFunc("GET /api/v1/branches/{branch}/custom-fields", s.protect(registry.Read, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		return s.Fields.Fields(ctx, r.PathValue("branch"))
	}))
	mux.HandleFunc("PUT /api/v1/branches/{branch}/custom-fields/{field}", s.protect(registry.EditFields, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		var input struct {
			Value json.RawMessage `json:"value"`
		}
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return s.Fields.SetField(ctx, r.PathValue("branch"), r.PathValue("field"), input.Value)
	}))
	mux.HandleFunc("POST /api/v1/admin/custom-field-definitions", s.protectStatus(registry.Administer, http.StatusCreated, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		var input registry.FieldDefinition
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return s.Fields.SaveFieldDefinition(ctx, input, true)
	}))
	mux.HandleFunc("PUT /api/v1/admin/custom-field-definitions/{field}", s.protect(registry.Administer, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		var input struct {
			Label     string `json:"label"`
			ValueType string `json:"value_type"`
		}
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return s.Fields.SaveFieldDefinition(ctx, registry.FieldDefinition{ID: r.PathValue("field"), Label: input.Label, ValueType: input.ValueType}, false)
	}))
}
