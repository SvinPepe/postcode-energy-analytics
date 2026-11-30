package operations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"postcode.energy/backend/internal/analytics"
	"postcode.energy/backend/internal/metering"
)

type stubInsights struct {
	alerts []analytics.Alert
	calls  int
}

func (s *stubInsights) Alerts(_ context.Context, _ metering.Key) ([]analytics.Alert, error) {
	s.calls++
	return s.alerts, nil
}

func TestValidationAndWorkflowSQL(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	key := metering.Key{BranchID: "branch-b", ResourceID: "water", Period: "2026-10"}
	alertID := "branch-b.water.2026-10"
	qty := "28"
	prio := "302.40"
	alert := analytics.Alert{
		Key:            key,
		ID:             alertID,
		CalculationID:  "calc-b",
		Quantity:       &qty,
		Unit:           "м³",
		Queue:          "check_consumption",
		Priority:       &prio,
		MoneyStatus:    "complete",
		Recommendation: "Сверить показания",
	}
	insights := &stubInsights{alerts: []analytics.Alert{alert}}
	svc := Service{DB: db, Insights: insights}
	ctx := context.Background()

	if _, err := svc.Get(ctx, "branch-b", "not-a-uuid"); !errors.Is(err, metering.ErrInvalid) {
		t.Fatalf("Get bad uuid = %v, want ErrInvalid", err)
	}
	if _, err := svc.Assign(ctx, "branch-b", "not-a-uuid", "Инженер", "2026-11-30"); !errors.Is(err, metering.ErrInvalid) {
		t.Fatalf("Assign bad uuid = %v, want ErrInvalid", err)
	}
	if _, err := svc.Assign(ctx, "branch-b", "00000000-0000-4000-8000-000000000001", "   ", "2026-11-30"); !errors.Is(err, metering.ErrInvalid) {
		t.Fatalf("Assign blank assignee = %v, want ErrInvalid", err)
	}
	if _, err := svc.Assign(ctx, "branch-b", "00000000-0000-4000-8000-000000000001", "Инженер", "30-11-2026"); !errors.Is(err, metering.ErrInvalid) {
		t.Fatalf("Assign bad date = %v, want ErrInvalid", err)
	}
	if _, err := svc.Request(ctx, key, "wrong-alert-id"); !errors.Is(err, metering.ErrInvalid) {
		t.Fatalf("Request mismatch alert = %v, want ErrInvalid", err)
	}

	// clarify_data card cannot create a check_consumption work order.
	insights.alerts = []analytics.Alert{{Key: key, ID: alertID, Queue: "clarify_data"}}
	mock.ExpectQuery("SELECT work_id,branch_id,COALESCE").
		WithArgs("branch-b", alertID).
		WillReturnError(sql.ErrNoRows)
	if _, err := svc.Request(ctx, key, alertID); !errors.Is(err, metering.ErrInvalid) {
		t.Fatalf("Request clarify_data = %v, want ErrInvalid", err)
	}

	// Valid request inserts work order.
	insights.alerts = []analytics.Alert{alert}
	rawBasis, _ := json.Marshal(alert)
	workID := "00000000-0000-4000-8000-000000000001"
	mock.ExpectQuery("SELECT work_id,branch_id,COALESCE").
		WithArgs("branch-b", alertID).
		WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("INSERT INTO work_orders").
		WithArgs("branch-b", alertID, string(rawBasis)).
		WillReturnRows(sqlmock.NewRows([]string{"work_id", "branch_id", "alert_id", "original_basis", "status", "assignee", "due_date", "title", "work_type", "contractor_id", "result", "external_id", "completed_on"}).
			AddRow(workID, "branch-b", alertID, rawBasis, "requested", nil, nil, "", nil, nil, "", nil, nil))

	created, err := svc.Request(ctx, key, alertID)
	if err != nil || created.ID != workID || created.Status != "requested" || created.Current != key {
		t.Fatalf("Request created = %+v, %v", created, err)
	}

	// Repeat request finds existing row without re-calling Insights.Alerts.
	callsBefore := insights.calls
	mock.ExpectQuery("SELECT work_id,branch_id,COALESCE").
		WithArgs("branch-b", alertID).
		WillReturnRows(sqlmock.NewRows([]string{"work_id", "branch_id", "alert_id", "original_basis", "status", "assignee", "due_date", "title", "work_type", "contractor_id", "result", "external_id", "completed_on"}).
			AddRow(workID, "branch-b", alertID, rawBasis, "requested", nil, nil, "", nil, nil, "", nil, nil))
	existing, err := svc.Request(ctx, key, alertID)
	if err != nil || existing.ID != workID || insights.calls != callsBefore {
		t.Fatalf("Request repeat = %+v, calls=%d->%d, err=%v", existing, callsBefore, insights.calls, err)
	}

	// Assign updates status and trims assignee.
	mock.ExpectQuery("UPDATE work_orders SET assignee=\\$3,due_date=\\$4,status='assigned'").
		WithArgs("branch-b", workID, "Дежурный инженер", "2026-11-30").
		WillReturnRows(sqlmock.NewRows([]string{"work_id", "branch_id", "alert_id", "original_basis", "status", "assignee", "due_date", "title", "work_type", "contractor_id", "result", "external_id", "completed_on"}).
			AddRow(workID, "branch-b", alertID, rawBasis, "assigned", "Дежурный инженер", "2026-11-30", "", nil, nil, "", nil, nil))
	assigned, err := svc.Assign(ctx, "branch-b", workID, "  Дежурный инженер  ", "2026-11-30")
	if err != nil || assigned.Status != "assigned" || *assigned.Assignee != "Дежурный инженер" || *assigned.DueDate != "2026-11-30" {
		t.Fatalf("Assign = %+v, %v", assigned, err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestListBranchesWithoutAccess(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	list, err := Service{DB: db}.ListBranches(context.Background(), nil)
	if err != nil || list == nil || len(list) != 0 {
		t.Fatalf("ListBranches(nil) = %+v, %v", list, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
