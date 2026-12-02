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

type reportOverviewStub struct {
	result analytics.Overview
}

type reportEfficiencyStub struct {
	scope  []string
	period string
}

func (*reportEfficiencyStub) Efficiency(context.Context, []string, metering.Key) (analytics.Efficiency, error) {
	return analytics.Efficiency{}, nil
}
func (*reportEfficiencyStub) ResourceRating(context.Context, []string, string) (analytics.ResourceRatingReport, error) {
	return analytics.ResourceRatingReport{}, nil
}
func (s *reportEfficiencyStub) ElectricityDeviations(_ context.Context, scope []string, period string) (map[string]analytics.ElectricityDeviation, error) {
	s.scope = append([]string{}, scope...)
	s.period = period
	quantity, index := "100", "102.56"
	return map[string]analytics.ElectricityDeviation{"branch-b": {Status: "assessed", ActualKWh: &quantity, Index: &index}}, nil
}

func (s reportOverviewStub) Overview(_ context.Context, scope []string, query analytics.OverviewQuery) (analytics.Overview, error) {
	if query.Period == "" {
		return analytics.Overview{}, metering.ErrInvalid
	}
	out := s.result
	out.Period = query.Period
	out.RegionID = query.RegionID
	allowed := map[string]bool{}
	for _, id := range scope {
		allowed[id] = true
	}
	filtered := make([]analytics.OverviewRow, 0, len(s.result.Rows))
	for _, row := range s.result.Rows {
		if allowed[row.ID] && (query.RegionID == "" || row.Region == query.RegionID) {
			filtered = append(filtered, row)
		}
	}
	out.Rows = filtered
	return out, nil
}

func TestReport261Endpoint(t *testing.T) {
	qty := "28"
	cost := "1693.44"
	elQty, legacy := "100", "702.23"
	efficiency := &reportEfficiencyStub{}
	overview := analytics.Overview{
		Resources: []registry.Resource{{ID: "water", Name: "Питьевая вода", Unit: "m3", UnitLabel: "м³"}},
		Rows: []analytics.OverviewRow{
			{
				Branch:          registry.Branch{ID: "branch-b", Name: "ОПС Б", Region: "77", Area: "120"},
				EfficiencyIndex: &legacy,
				Metrics: []analytics.ResourceMetric{
					{ResourceID: "water", Unit: "m3", Quantity: &qty, Cost: &cost, CostStatus: "complete", Status: "check_consumption"},
					{ResourceID: "EL", Unit: "kWh", Quantity: &elQty, CostStatus: "missing_tariff"},
				},
			},
			{
				Branch: registry.Branch{ID: "branch-foreign", Name: "ОПС Чужое", Region: "47", Area: "100"},
			},
		},
	}
	server := Server{
		Auth: fakeAuth{"manager-token": "manager"},
		Registry: &fakeRegistry{actors: map[string]registry.Actor{
			"manager": {UserID: "manager", Role: "regional_manager", BranchIDs: []string{"branch-b"}},
		}},
		Overview:   reportOverviewStub{result: overview},
		Efficiency: efficiency,
	}
	mux := http.NewServeMux()
	server.Routes(mux)

	call := func(path, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}

	if got := call("/api/v1/analytics/report-261fz?period=2026-10", ""); got.Code != 401 {
		t.Fatalf("unauthenticated status = %d, want 401", got.Code)
	}
	if got := call("/api/v1/analytics/report-261fz?period=2026-10&format=pdf", "manager-token"); got.Code != 400 {
		t.Fatalf("bad format status = %d, want 400", got.Code)
	}
	if got := call("/api/v1/analytics/report-261fz?period=2026-10&section=bad", "manager-token"); got.Code != 400 {
		t.Fatalf("bad section status = %d, want 400", got.Code)
	}
	if got := call("/api/v1/analytics/report-261fz?period=2026-10&format=xlsx", "manager-token"); got.Code != 200 || got.Header().Get("Content-Type") != metering.ExcelMediaType {
		t.Fatalf("xlsx status=%d type=%s body=%s", got.Code, got.Header().Get("Content-Type"), got.Body.String())
	}
	gotCSV := call("/api/v1/analytics/report-261fz?period=2026-10&format=csv&section=consumption", "manager-token")
	if gotCSV.Code != 200 || gotCSV.Header().Get("Content-Type") != metering.CSVMediaType {
		t.Fatalf("csv status=%d type=%s", gotCSV.Code, gotCSV.Header().Get("Content-Type"))
	}
	body := gotCSV.Body.String()
	if !strings.Contains(body, "ОПС Б") || strings.Contains(body, "ОПС Чужое") {
		t.Fatalf("unexpected scoped csv body: %s", body)
	}
	if !strings.Contains(body, "102,56") || strings.Contains(body, "702,23") {
		t.Fatal("export used legacy index")
	}
	if !reflect.DeepEqual(efficiency.scope, []string{"branch-b"}) || efficiency.period != "2026-10" {
		t.Fatalf("efficiency scope/period: %+v", efficiency)
	}
}
