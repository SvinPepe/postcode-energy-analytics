package api

import (
	"context"
	"log"
	"net/http"

	"postcode.energy/backend/internal/operations"
	"postcode.energy/backend/internal/registry"
)

func (s Server) clarificationRoutes(mux *http.ServeMux) {
	clarifier, ok := s.Works.(operations.Clarifier)
	if !ok {
		return
	}
	const root = "/api/v1"
	const branch = root + "/branches/{branch}"

	mux.HandleFunc("GET "+root+"/clarifications", s.protect(registry.Read, func(ctx context.Context, a registry.Actor, _ *http.Request) (any, error) {
		return clarifier.ListBranchClarifications(ctx, a.BranchIDs)
	}))
	mux.HandleFunc("GET "+branch+"/clarifications", s.protect(registry.Read, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		return clarifier.ListClarifications(ctx, r.PathValue("branch"))
	}))
	mux.HandleFunc("POST "+branch+"/clarifications", s.protect(registry.Clarify, func(ctx context.Context, a registry.Actor, r *http.Request) (any, error) {
		var p operations.ClarifyInput
		if err := decode(r, &p); err != nil {
			return nil, err
		}
		return clarifier.RequestClarification(ctx, r.PathValue("branch"), a.UserID, p)
	}))
	mux.HandleFunc("POST "+branch+"/clarifications/resolve", s.protect(registry.Record, func(ctx context.Context, a registry.Actor, r *http.Request) (any, error) {
		var p operations.ResolveClarificationInput
		if err := decode(r, &p); err != nil {
			return nil, err
		}
		return clarifier.ResolveClarificationByKey(ctx, r.PathValue("branch"), a.UserID, p)
	}))
	mux.HandleFunc("POST "+branch+"/clarifications/{clarification}/resolve", s.protect(registry.Record, func(ctx context.Context, a registry.Actor, r *http.Request) (any, error) {
		var p operations.ResolveClarificationInput
		if err := decode(r, &p); err != nil {
			return nil, err
		}
		return clarifier.ResolveClarification(ctx, r.PathValue("branch"), a.UserID, r.PathValue("clarification"), p)
	}))
}

func (s Server) syncBranchClarifications(ctx context.Context, branch, actorID string) {
	clarifier, ok := s.Works.(operations.Clarifier)
	if !ok {
		return
	}
	if err := clarifier.SyncBranchClarifications(ctx, branch, actorID); err != nil {
		log.Printf("sync branch clarifications branch=%s: %v", branch, err)
	}
}
