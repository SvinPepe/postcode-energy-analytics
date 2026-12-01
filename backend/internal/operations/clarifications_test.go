package operations

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"postcode.energy/backend/internal/analytics"
	"postcode.energy/backend/internal/metering"
	"postcode.energy/backend/internal/registry"
)

type stubUsageReader map[metering.Key]metering.Calculation

func (s stubUsageReader) Calculation(_ context.Context, k metering.Key) (metering.Calculation, error) {
	if c, ok := s[k]; ok {
		return c, nil
	}
	return metering.Calculation{}, sql.ErrNoRows
}

func TestIsBranchLocalWork(t *testing.T) {
	str := func(v string) *string { return &v }
	if !(Work{WorkType: str("cleaning")}).IsBranchLocal() {
		t.Fatal("cleaning without alert or contractor should be local")
	}
	if !(Work{WorkType: str("inspection")}).IsBranchLocal() {
		t.Fatal("inspection without alert or contractor should be local")
	}
	if (Work{WorkType: str("maintenance")}).IsBranchLocal() {
		t.Fatal("maintenance requires operations")
	}
	if (Work{WorkType: str("cleaning"), AlertID: "branch-b.water.2026-10"}).IsBranchLocal() {
		t.Fatal("alert-linked work requires operations")
	}
	if (Work{WorkType: str("cleaning"), ContractorID: str("CTR-47-cleaning")}).IsBranchLocal() {
		t.Fatal("contractor work requires operations")
	}
	if (Work{WorkType: str("inspection"), Basis: analytics.Alert{ID: "branch-b.water.2026-10"}}).IsBranchLocal() {
		t.Fatal("escalated inspection requires operations")
	}
}

func TestClarificationLifecycleSQL(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	key := metering.Key{BranchID: "NET-16-KZN-OPS-02", ResourceID: "EL", Period: "2026-10"}
	qtyZero := "0"
	alert := analytics.Alert{
		Key:            key,
		ID:             analytics.AlertID(key),
		CalculationID:  "calc-0",
		Quantity:       &qtyZero,
		Unit:           "kWh",
		Signals:        []analytics.Signal{},
		Queue:          "clarify_data",
		ReasonCode:     "suspicious_zero",
		MoneyStatus:    "complete",
		Recommendation: "Сверьте показание.",
	}
	insights := &stubInsights{alerts: []analytics.Alert{alert}}
	usage := stubUsageReader{
		key: {Key: key, ID: "calc-0", Unit: "kWh", Quantity: &qtyZero, Coverage: "complete", CostStatus: "complete"},
	}
	svc := Service{DB: db, Insights: insights, Usage: usage, ClarificationActor: func(_ context.Context, id string) (registry.Actor, error) {
		if id != "u-mgr" {
			t.Fatalf("comparison scope loaded for %q, want requester", id)
		}
		return registry.Actor{Role: "regional_manager", BranchIDs: []string{key.BranchID}}, nil
	}}
	ctx := context.Background()

	cols := []string{"clarification_id", "branch_id", "resource_id", "period", "alert_id", "source_queue", "reason_code", "calculation_id", "prompt", "status", "resolution_note", "requested_at", "resolved_at", "escalated_work_id", "requested_by"}
	clarifyID := "00000000-0000-4000-8000-000000000201"
	workID := "00000000-0000-4000-8000-000000000301"

	// Request clarification inserts open task.
	mock.ExpectBegin()
	mock.ExpectExec("SELECT pg_advisory_xact_lock").WithArgs("branch_clarifications:" + alert.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT clarification_id,branch_id").
		WithArgs(key.BranchID, key.ResourceID, key.Period).
		WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("INSERT INTO branch_clarifications").
		WithArgs(key.BranchID, key.ResourceID, key.Period, alert.ID, "clarify_data", "suspicious_zero", "calc-0", alert.Recommendation, "u-mgr").
		WillReturnRows(sqlmock.NewRows(cols).AddRow(clarifyID, key.BranchID, key.ResourceID, key.Period, alert.ID, "clarify_data", "suspicious_zero", "calc-0", alert.Recommendation, "open", "", "2026-12-01T12:00:00Z", nil, nil, "u-mgr"))
	mock.ExpectCommit()

	created, err := svc.RequestClarification(ctx, key.BranchID, "u-mgr", ClarifyInput{ResourceID: "EL", Period: "2026-10"})
	if err != nil || created.ID != clarifyID || created.Status != "open" {
		t.Fatalf("RequestClarification = %+v, %v", created, err)
	}

	// confirm_zero requires non-empty note.
	if _, err := svc.ResolveClarificationByKey(ctx, key.BranchID, "u-emp", ResolveClarificationInput{ResourceID: "EL", Period: "2026-10", Action: "confirm_zero"}); !errors.Is(err, metering.ErrInvalid) {
		t.Fatalf("empty confirm_zero note = %v, want ErrInvalid", err)
	}

	// Escalate creates a work order for operations and links it to the clarification.
	mock.ExpectQuery("SELECT resource_id,period FROM branch_clarifications").
		WithArgs(key.BranchID, clarifyID).
		WillReturnRows(sqlmock.NewRows([]string{"resource_id", "period"}).AddRow(key.ResourceID, key.Period))
	mock.ExpectBegin()
	mock.ExpectExec("SELECT pg_advisory_xact_lock").WithArgs("branch_clarifications:" + alert.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT clarification_id,branch_id.*FOR UPDATE").
		WithArgs(key.BranchID, key.ResourceID, key.Period).
		WillReturnRows(sqlmock.NewRows(cols).AddRow(clarifyID, key.BranchID, key.ResourceID, key.Period, alert.ID, "clarify_data", "suspicious_zero", "calc-0", alert.Recommendation, "open", "", "2026-12-01T12:00:00Z", nil, nil, "u-mgr"))
	mock.ExpectQuery("SELECT EXISTS\\(SELECT 1 FROM work_types").WithArgs("verification").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectQuery("SELECT work_id::text FROM work_orders").WithArgs(key.BranchID, alert.ID, nil).WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("SELECT EXISTS\\(SELECT 1 FROM work_orders WHERE alert_id").WithArgs(alert.ID).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectQuery("INSERT INTO work_orders").WillReturnRows(sqlmock.NewRows([]string{"work_id"}).AddRow(workID))
	mock.ExpectQuery("INSERT INTO branch_clarifications").
		WillReturnRows(sqlmock.NewRows(cols).AddRow(clarifyID, key.BranchID, key.ResourceID, key.Period, alert.ID, "clarify_data", "suspicious_zero", "calc-0", alert.Recommendation, "escalated", "Счётчик завис", "2026-12-01T12:00:00Z", "2026-12-01T12:10:00Z", workID, "u-mgr"))
	mock.ExpectCommit()

	escalated, err := svc.ResolveClarification(ctx, key.BranchID, "u-emp", clarifyID, ResolveClarificationInput{
		Action: "escalate", Note: "Счётчик завис", WorkType: "verification",
	})
	if err != nil || escalated.Status != "escalated" || escalated.EscalatedWorkID == nil || *escalated.EscalatedWorkID != workID {
		t.Fatalf("ResolveClarification escalate = %+v, %v", escalated, err)
	}

	// The corrected calculation clears a growth alert in the original requester's scope.
	insights.alerts = []analytics.Alert{}
	qtyCorrected := "10"
	usage[key] = metering.Calculation{Key: key, ID: "calc-corrected", Unit: "kWh", Quantity: &qtyCorrected, Coverage: "complete", CostStatus: "complete"}
	mock.ExpectQuery("SELECT clarification_id,branch_id").
		WithArgs(key.BranchID).
		WillReturnRows(sqlmock.NewRows(cols).AddRow(clarifyID, key.BranchID, key.ResourceID, key.Period, alert.ID, "check_consumption", "consumption_growth", "calc-growth", alert.Recommendation, "open", "", "2026-12-01T12:00:00Z", nil, nil, "u-mgr"))
	mock.ExpectExec("UPDATE branch_clarifications").
		WithArgs(clarifyID, "u-emp", "calc-corrected", "calc-growth", "check_consumption", "u-mgr").
		WillReturnResult(sqlmock.NewResult(0, 1))
	if err := svc.SyncBranchClarifications(ctx, key.BranchID, "u-emp"); err != nil {
		t.Fatalf("SyncBranchClarifications = %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
