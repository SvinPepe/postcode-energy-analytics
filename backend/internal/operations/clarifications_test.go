package operations

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"postcode.energy/backend/internal/analytics"
	"postcode.energy/backend/internal/metering"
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
	if !IsBranchLocalWork(str("cleaning"), "", nil) {
		t.Fatal("cleaning without alert or contractor should be local")
	}
	if !IsBranchLocalWork(str("inspection"), "", nil) {
		t.Fatal("inspection without alert or contractor should be local")
	}
	if IsBranchLocalWork(str("maintenance"), "", nil) {
		t.Fatal("maintenance requires operations")
	}
	if IsBranchLocalWork(str("cleaning"), "branch-b.water.2026-10", nil) {
		t.Fatal("alert-linked work requires operations")
	}
	if IsBranchLocalWork(str("cleaning"), "", str("CTR-47-cleaning")) {
		t.Fatal("contractor work requires operations")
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
	svc := Service{DB: db, Insights: insights, Usage: usage}
	ctx := context.Background()

	cols := []string{"clarification_id", "branch_id", "resource_id", "period", "alert_id", "source_queue", "reason_code", "calculation_id", "prompt", "status", "resolution_note", "requested_at", "resolved_at", "escalated_work_id"}
	clarifyID := "00000000-0000-4000-8000-000000000201"
	workID := "00000000-0000-4000-8000-000000000301"

	// Request clarification inserts open task.
	mock.ExpectQuery("SELECT clarification_id,branch_id").
		WithArgs(key.BranchID, key.ResourceID, key.Period).
		WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("INSERT INTO branch_clarifications").
		WithArgs(key.BranchID, key.ResourceID, key.Period, alert.ID, "clarify_data", "suspicious_zero", "calc-0", alert.Recommendation, "u-mgr").
		WillReturnRows(sqlmock.NewRows(cols).AddRow(clarifyID, key.BranchID, key.ResourceID, key.Period, alert.ID, "clarify_data", "suspicious_zero", "calc-0", alert.Recommendation, "open", "", "2026-12-01T12:00:00Z", nil, nil))

	created, err := svc.RequestClarification(ctx, key.BranchID, "u-mgr", ClarifyInput{ResourceID: "EL", Period: "2026-10"})
	if err != nil || created.ID != clarifyID || created.Status != "open" {
		t.Fatalf("RequestClarification = %+v, %v", created, err)
	}

	// confirm_zero requires non-empty note.
	if _, err := svc.ResolveClarificationByKey(ctx, key.BranchID, "u-emp", ResolveClarificationInput{ResourceID: "EL", Period: "2026-10", Action: "confirm_zero"}); !errors.Is(err, metering.ErrInvalid) {
		t.Fatalf("empty confirm_zero note = %v, want ErrInvalid", err)
	}

	// Escalate creates a work order for operations and links it to the clarification.
	mock.ExpectQuery("SELECT clarification_id,branch_id").
		WithArgs(key.BranchID, clarifyID).
		WillReturnRows(sqlmock.NewRows(cols).AddRow(clarifyID, key.BranchID, key.ResourceID, key.Period, alert.ID, "clarify_data", "suspicious_zero", "calc-0", alert.Recommendation, "open", "", "2026-12-01T12:00:00Z", nil, nil))
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT EXISTS\\(SELECT 1 FROM work_types").WithArgs("verification").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectQuery("SELECT work_id::text FROM work_orders").WithArgs(key.BranchID, alert.ID).WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("SELECT EXISTS\\(SELECT 1 FROM work_orders WHERE alert_id").WithArgs(alert.ID).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectQuery("INSERT INTO work_orders").WillReturnRows(sqlmock.NewRows([]string{"work_id"}).AddRow(workID))
	mock.ExpectQuery("INSERT INTO branch_clarifications").
		WillReturnRows(sqlmock.NewRows(cols).AddRow(clarifyID, key.BranchID, key.ResourceID, key.Period, alert.ID, "clarify_data", "suspicious_zero", "calc-0", alert.Recommendation, "escalated", "Счётчик завис", "2026-12-01T12:00:00Z", "2026-12-01T12:10:00Z", workID))
	mock.ExpectCommit()

	escalated, err := svc.ResolveClarification(ctx, key.BranchID, "u-emp", clarifyID, ResolveClarificationInput{
		Action: "escalate", Note: "Счётчик завис", WorkType: "verification",
	})
	if err != nil || escalated.Status != "escalated" || escalated.EscalatedWorkID == nil || *escalated.EscalatedWorkID != workID {
		t.Fatalf("ResolveClarification escalate = %+v, %v", escalated, err)
	}

	// SyncBranchClarifications auto-closes open clarify_data once reading fixes the alert.
	insights.alerts = []analytics.Alert{}
	mock.ExpectQuery("SELECT clarification_id,branch_id").
		WithArgs(key.BranchID).
		WillReturnRows(sqlmock.NewRows(cols).AddRow(clarifyID, key.BranchID, key.ResourceID, key.Period, alert.ID, "clarify_data", "suspicious_zero", "calc-0", alert.Recommendation, "open", "", "2026-12-01T12:00:00Z", nil, nil))
	mock.ExpectExec("UPDATE branch_clarifications").
		WithArgs(clarifyID, "u-emp").
		WillReturnResult(sqlmock.NewResult(0, 1))
	if err := svc.SyncBranchClarifications(ctx, key.BranchID, "u-emp"); err != nil {
		t.Fatalf("SyncBranchClarifications = %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
