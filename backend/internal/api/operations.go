package api

import (
	"context"
	"log"
	"net/http"
	"strings"

	"postcode.energy/backend/internal/operations"
	"postcode.energy/backend/internal/registry"
)

func canAssignPlannedWork(a registry.Actor, p operations.PlanInput) bool {
	return strings.TrimSpace(p.Assignee) == "" || a.Role == "operations" ||
		(a.Role == "branch_manager" && operations.IsBranchLocalType(p.WorkType) && p.ContractorID == "")
}

func (s Server) planningRoutes(mux *http.ServeMux) {
	planner, ok := s.Works.(operations.Planner)
	if !ok {
		return
	}
	const root = "/api/v1"
	mux.HandleFunc("PUT "+root+"/branches/{branch}/works/{work}/contractor", s.protect(registry.Assign, func(ctx context.Context, a registry.Actor, r *http.Request) (any, error) {
		var p struct {
			ID string `json:"contractor_id"`
		}
		if err := decode(r, &p); err != nil {
			return nil, err
		}
		return planner.SetContractor(ctx, r.PathValue("branch"), r.PathValue("work"), p.ID)
	}))
	mux.HandleFunc("GET "+root+"/contractors", s.protect(registry.Read, func(ctx context.Context, a registry.Actor, r *http.Request) (any, error) {
		return planner.Contractors(ctx, a.BranchIDs)
	}))
	mux.HandleFunc("GET "+root+"/reminders", s.protect(registry.Read, func(ctx context.Context, a registry.Actor, r *http.Request) (any, error) {
		return planner.Reminders(ctx, a.BranchIDs)
	}))
	mux.HandleFunc("POST "+root+"/branches/{branch}/planned-works", s.protect(registry.PlanWork, func(ctx context.Context, a registry.Actor, r *http.Request) (any, error) {
		var p operations.PlanInput
		if err := decode(r, &p); err != nil {
			return nil, err
		}
		if !canAssignPlannedWork(a, p) {
			return nil, HTTPError{http.StatusForbidden, "Назначение исполнителя по этому виду работ доступно эксплуатации"}
		}
		work, err := planner.Plan(ctx, r.PathValue("branch"), p)
		if err == nil {
			log.Printf("planned_work actor=%s work=%s", a.UserID, work.ID)
		}
		return work, err
	}))
	mux.HandleFunc("POST "+root+"/branches/{branch}/works/{work}/transition", s.protect(registry.Perform, func(ctx context.Context, a registry.Actor, r *http.Request) (any, error) {
		var p operations.TransitionInput
		if err := decode(r, &p); err != nil {
			return nil, err
		}
		branchID, workID := r.PathValue("branch"), r.PathValue("work")
		if a.Role == "branch_manager" {
			w, err := s.Works.Get(ctx, branchID, workID)
			if err != nil {
				return nil, err
			}
			local := w.IsBranchLocal()
			if !local && w.AlertID == "" {
				return nil, HTTPError{http.StatusForbidden, "Выполнение инженерных и подрядных работ контролирует служба эксплуатации"}
			}
			if !local && p.Status != "in_progress" && p.Status != "completed" {
				return nil, HTTPError{http.StatusForbidden, "Ответственный может начать и завершить назначенную работу"}
			}
		}
		return planner.Transition(ctx, branchID, workID, p)
	}))
}
