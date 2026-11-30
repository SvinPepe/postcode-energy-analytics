package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"postcode.energy/backend/internal/analytics"
	"postcode.energy/backend/internal/metering"
	"postcode.energy/backend/internal/registry"
)

type overviewProbe struct {
	calls int
	scope []string
	query analytics.OverviewQuery
}

type alertReaderFunc func(context.Context, metering.Key) ([]analytics.Alert, error)

func (f alertReaderFunc) Alerts(ctx context.Context, key metering.Key) ([]analytics.Alert, error) {
	return f(ctx, key)
}

func TestRecommendationReadsCurrentAccess(t *testing.T) {
	manager := registry.Actor{UserID: "manager", Role: "regional_manager", BranchIDs: []string{"branch-b"}}
	reg := &fakeRegistry{actors: map[string]registry.Actor{
		"manager":  manager,
		"employee": {UserID: "employee", Role: "employee", BranchIDs: []string{"branch-b"}},
	}}
	key := metering.Key{BranchID: "branch-b", ResourceID: "water", Period: "2026-10"}
	card := analytics.Alert{Key: key, Recommendation: "Проверить расход воды."}
	var reads, reservations int
	var questions []string
	server := Server{
		Auth:     fakeAuth{"manager-token": manager.UserID, "employee-token": "employee"},
		Registry: reg,
		Insights: alertReaderFunc(func(_ context.Context, k metering.Key) ([]analytics.Alert, error) {
			reads++
			if k != key {
				return nil, nil
			}
			return []analytics.Alert{card}, nil
		}),
		Assistant: analytics.Assistant{
			Reserve: func(context.Context) (bool, error) {
				reservations++
				return true, nil
			},
			Generate: func(_ context.Context, got analytics.Alert, question string) (string, error) {
				if !reflect.DeepEqual(got, card) {
					t.Fatalf("unexpected card: %+v", got)
				}
				questions = append(questions, question)
				return got.Recommendation, nil
			},
		},
	}
	mux := http.NewServeMux()
	server.Routes(mux)
	request := func(token, branch, period, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		path := "/api/v1/branches/" + branch + "/alerts/recommendation?resource_id=water&period=" + period
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("recommendation status = %d, want %d: %s", w.Code, status, w.Body)
		}
		return w
	}
	request("", key.BranchID, key.Period, "{}", 401)
	request("employee-token", key.BranchID, key.Period, "{}", 403)
	request("manager-token", "foreign", key.Period, "{}", 403)
	request("manager-token", key.BranchID, key.Period, `{"question":"`+strings.Repeat("я", 501)+`"}`, 400)
	request("manager-token", key.BranchID, key.Period, `{"question":null}`, 400)
	request("manager-token", key.BranchID, key.Period, `{"priority_rub":"100"}`, 400)
	if reads != 0 || reservations != 0 {
		t.Fatalf("invalid requests read %d cards and reserved %d calls", reads, reservations)
	}
	request("manager-token", key.BranchID, "2026-09", "{}", 404)
	w := request("manager-token", key.BranchID, key.Period, "{}", 200)
	var out analytics.Recommendation
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Source != "llm" || out.Answer != card.Recommendation {
		t.Fatalf("recommendation: %+v, %v", out, err)
	}
	card.Recommendation = "Сверить показания за период."
	w = request("manager-token", key.BranchID, key.Period, `{"question":"  Что проверить? "}`, 200)
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Answer != card.Recommendation {
		t.Fatalf("follow-up did not use the current card: %+v, %v", out, err)
	}
	manager.BranchIDs = nil
	reg.actors[manager.UserID] = manager
	request("manager-token", key.BranchID, key.Period, "{}", 403)
	if reads != 3 || reservations != 2 || !reflect.DeepEqual(questions, []string{"", "Что проверить?"}) {
		t.Fatalf("reads = %d, reservations = %d, questions = %q", reads, reservations, questions)
	}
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
