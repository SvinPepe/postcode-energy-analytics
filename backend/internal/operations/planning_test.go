package operations

import (
	"context"
	"encoding/json"
	"github.com/DATA-DOG/go-sqlmock"
	"strings"
	"testing"
)

func TestLifecycleTransitions(t *testing.T) {
	states := []string{"requested", "assigned", "in_progress", "completed", "cancelled", "unknown"}
	allowed := map[[2]string]bool{{"requested", "cancelled"}: true, {"assigned", "in_progress"}: true, {"assigned", "cancelled"}: true, {"in_progress", "completed"}: true, {"in_progress", "cancelled"}: true}
	for _, from := range states {
		for _, to := range states {
			if got := validTransition(from, to); got != allowed[[2]string{from, to}] {
				t.Errorf("%s -> %s: %v", from, to, got)
			}
		}
	}
}

func TestUnicodeWorkLimitsAreCharacters(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := Service{DB: db}
	ctx := context.Background()
	mock.ExpectQuery("SELECT EXISTS").WillReturnRows(sqlmock.NewRows([]string{"valid"}).AddRow(true))
	mock.ExpectQuery("INSERT INTO work_orders").WillReturnRows(sqlmock.NewRows([]string{"work_id", "branch_id", "alert_id", "original_basis", "status", "assignee", "due_date", "title", "work_type", "contractor_id", "result", "external_id", "completed_on"}).AddRow("00000000-0000-4000-8000-000000000001", "branch-b", "", "{}", "requested", nil, "2026-12-01", strings.Repeat("Я", 500), "inspection", nil, "", nil, nil))
	if _, err = s.Plan(ctx, "branch-b", PlanInput{Title: strings.Repeat("Я", 500), Assignee: strings.Repeat("Ю", 200), WorkType: "inspection", DueDate: "2026-12-01"}); err != nil {
		t.Fatal("valid Cyrillic title rejected", err)
	}
	mock.ExpectBegin()
	mock.ExpectQuery("UPDATE work_orders").WillReturnRows(sqlmock.NewRows([]string{"work_id", "branch_id", "alert_id", "original_basis", "status", "assignee", "due_date", "title", "work_type", "contractor_id", "result", "external_id", "completed_on"}).AddRow("00000000-0000-4000-8000-000000000001", "branch-b", "", "{}", "completed", nil, "2026-12-01", "Работа", "inspection", nil, strings.Repeat("Я", 4000), nil, "2026-11-30"))
	mock.ExpectExec("UPDATE work_reminders").WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectCommit()
	if _, err = s.Transition(ctx, "branch-b", "00000000-0000-4000-8000-000000000001", TransitionInput{From: "in_progress", Status: "completed", Result: strings.Repeat("Я", 4000)}); err != nil {
		t.Fatal("valid Cyrillic result rejected", err)
	}
	if _, err = s.Plan(ctx, "branch-b", PlanInput{Title: strings.Repeat("Я", 501), DueDate: "2026-12-01"}); err == nil {
		t.Fatal("oversized title accepted")
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
func TestPlannedWorkHasNoInventedCalculation(t *testing.T) {
	raw, err := json.Marshal(Work{ID: "work", Status: "requested"})
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err = json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["original_basis"] != nil || payload["current_calculation_ref"] != nil {
		t.Fatalf("planned work contains invented basis: %s", raw)
	}
}
