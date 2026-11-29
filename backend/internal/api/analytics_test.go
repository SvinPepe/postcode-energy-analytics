package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"postcode.energy/backend/internal/analytics"
	"postcode.energy/backend/internal/registry"
)

type overviewProbe struct {
	calls int
	scope []string
	query analytics.OverviewQuery
}

func (p *overviewProbe) Overview(_ context.Context, scope []string, query analytics.OverviewQuery) (analytics.Overview, error) {
	p.calls++
	p.scope = scope
	p.query = query
	return analytics.Overview{Period: query.Period}, nil
}

func TestOverviewAuthenticatedScopeAndSelection(t *testing.T) {
	probe := &overviewProbe{}
	server := Server{Auth: fakeAuth{"employee-token": "employee"}, Registry: &fakeRegistry{actors: map[string]registry.Actor{
		"employee": {UserID: "employee", Role: "employee", BranchIDs: []string{"branch-b"}},
	}}, Overview: probe}
	mux := http.NewServeMux()
	server.Routes(mux)
	request := func(path, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	if got := request("/api/v1/analytics/overview?period=2026-10", ""); got.Code != 401 || probe.calls != 0 {
		t.Fatalf("unauthenticated overview: %d", got.Code)
	}
	if got := request("/api/v1/analytics/overview?period=2026-10&region_id=47&resources=water,EL", "employee-token"); got.Code != 200 {
		t.Fatalf("overview: %d", got.Code)
	}
	if !reflect.DeepEqual(probe.scope, []string{"branch-b"}) || !reflect.DeepEqual(probe.query.Resources, []string{"water", "EL"}) || probe.query.RegionID != "47" {
		t.Fatalf("scope/query: %+v", probe)
	}
	request("/api/v1/analytics/overview?period=2026-10&resources=", "employee-token")
	if probe.query.Resources == nil || len(probe.query.Resources) != 0 {
		t.Fatal("empty selection must not become all resources")
	}
	request("/api/v1/analytics/overview?period=2026-10", "employee-token")
	if probe.query.Resources != nil {
		t.Fatal("omitted selection should retain the catalog default")
	}
}
