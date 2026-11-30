package operations

import (
	"context"
	"database/sql"
	"github.com/google/uuid"
	"postcode.energy/backend/internal/metering"
	"strings"
	"time"
	"unicode/utf8"
)

// Planner extends the existing assignment contract without breaking other modules.
type Planner interface {
	SetContractor(context.Context, string, string, string) (Work, error)
	Plan(context.Context, string, PlanInput) (Work, error)
	Transition(context.Context, string, string, TransitionInput) (Work, error)
	Contractors(context.Context, []string) ([]Contractor, error)
	Reminders(context.Context, []string) ([]Reminder, error)
}

func (s Service) SetContractor(ctx context.Context, branch, id, contractor string) (Work, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Work{}, metering.ErrInvalid
	}
	var valid bool
	err := s.DB.QueryRowContext(ctx, `SELECT $3='' OR EXISTS(SELECT 1 FROM contractors c JOIN branches b ON b.region_id=c.region_id JOIN work_orders w ON w.branch_id=b.branch_id WHERE w.work_id=$2::uuid AND b.branch_id=$1 AND c.contractor_id=$3 AND c.work_type=COALESCE(w.work_type,'inspection'))`, branch, id, contractor).Scan(&valid)
	if err != nil {
		return Work{}, err
	}
	if !valid {
		return Work{}, metering.ErrInvalid
	}
	return scan(s.DB.QueryRowContext(ctx, `UPDATE work_orders SET contractor_id=NULLIF($3,'') WHERE branch_id=$1 AND work_id=$2::uuid AND status IN ('requested','assigned') RETURNING `+columns, branch, id, contractor))
}

type PlanInput struct {
	Title        string `json:"title"`
	WorkType     string `json:"work_type"`
	Assignee     string `json:"assignee"`
	DueDate      string `json:"due_date"`
	ContractorID string `json:"contractor_id"`
}
type TransitionInput struct {
	From   string `json:"from_status"`
	Status string `json:"status"`
	Result string `json:"result"`
}
type Contractor struct {
	ID       string `json:"contractor_id"`
	Name     string `json:"name"`
	RegionID string `json:"region_id"`
	WorkType string `json:"work_type"`
}
type Reminder struct {
	ID          string `json:"reminder_id"`
	WorkID      string `json:"work_id"`
	BranchID    string `json:"branch_id"`
	Title       string `json:"title"`
	ScheduledOn string `json:"scheduled_on"`
	Status      string `json:"status"`
}

func validTransition(from, to string) bool {
	return (from == "requested" && to == "cancelled") || (from == "assigned" && (to == "in_progress" || to == "cancelled")) || (from == "in_progress" && (to == "completed" || to == "cancelled"))
}

func (s Service) Plan(ctx context.Context, branch string, p PlanInput) (Work, error) {
	return s.PlanOnce(ctx, branch, uuid.NewString(), p)
}
func (s Service) PlanOnce(ctx context.Context, branch, id string, p PlanInput) (Work, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Work{}, metering.ErrInvalid
	}
	p.Title = strings.TrimSpace(p.Title)
	p.Assignee = strings.TrimSpace(p.Assignee)
	if len(p.Title) == 0 || utf8.RuneCountInString(p.Title) > 500 || utf8.RuneCountInString(p.Assignee) > 200 {
		return Work{}, metering.ErrInvalid
	}
	if _, err := time.Parse(time.DateOnly, p.DueDate); err != nil {
		return Work{}, metering.ErrInvalid
	}
	var valid bool
	err := s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM work_types WHERE work_type=$1) AND ($2='' OR EXISTS(SELECT 1 FROM contractors c JOIN branches b ON b.region_id=c.region_id WHERE b.branch_id=$3 AND c.contractor_id=$2 AND c.work_type=$1))`, p.WorkType, p.ContractorID, branch).Scan(&valid)
	if err != nil {
		return Work{}, err
	}
	if !valid {
		return Work{}, metering.ErrInvalid
	}
	status := "requested"
	if p.Assignee != "" {
		status = "assigned"
	}
	w, err := scan(s.DB.QueryRowContext(ctx, `INSERT INTO work_orders(work_id,branch_id,original_basis,title,work_type,assignee,due_date,contractor_id,status) VALUES($8::uuid,$1,'{}',$2,$3,NULLIF($4,''),$5,NULLIF($6,''),$7) ON CONFLICT(work_id) DO NOTHING RETURNING `+columns, branch, p.Title, p.WorkType, p.Assignee, p.DueDate, p.ContractorID, status, id))
	if err == sql.ErrNoRows {
		return s.Get(ctx, branch, id)
	}
	return w, err
}

func (s Service) Transition(ctx context.Context, branch, id string, p TransitionInput) (Work, error) {
	return s.transition(ctx, branch, id, p, nil)
}
func (s Service) TransitionIf(ctx context.Context, branch, id string, p TransitionInput, before Work) (Work, error) {
	return s.transition(ctx, branch, id, p, &before)
}
func (s Service) transition(ctx context.Context, branch, id string, p TransitionInput, before *Work) (Work, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Work{}, metering.ErrInvalid
	}
	p.Result = strings.TrimSpace(p.Result)
	if !validTransition(p.From, p.Status) || utf8.RuneCountInString(p.Result) > 4000 || ((p.Status == "completed" || p.Status == "cancelled") && p.Result == "") {
		return Work{}, metering.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Work{}, err
	}
	defer tx.Rollback()
	query := `UPDATE work_orders SET status=$3,result=$4,completed_on=CASE WHEN $3='completed' THEN CURRENT_DATE ELSE NULL END WHERE branch_id=$1 AND work_id=$2::uuid AND status=$5`
	args := []any{branch, id, p.Status, p.Result, p.From}
	if before != nil {
		query += ` AND assignee IS NOT DISTINCT FROM $6 AND due_date IS NOT DISTINCT FROM $7::date AND contractor_id IS NOT DISTINCT FROM $8 AND result=$9`
		args = append(args, before.Assignee, before.DueDate, before.ContractorID, before.Result)
	}
	w, err := scan(tx.QueryRowContext(ctx, query+" RETURNING "+columns, args...))
	if err == sql.ErrNoRows {
		return Work{}, metering.ErrConflict
	}
	if err != nil {
		return Work{}, err
	}
	if p.Status == "completed" || p.Status == "cancelled" {
		if _, err = tx.ExecContext(ctx, `UPDATE work_reminders SET status='cancelled' WHERE work_id=$1::uuid AND status='pending'`, id); err != nil {
			return Work{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return Work{}, err
	}
	return w, nil
}
func (s Service) Contractors(ctx context.Context, branches []string) ([]Contractor, error) {
	result := []Contractor{}
	rows, err := s.DB.QueryContext(ctx, `SELECT contractor_id,name,region_id,work_type FROM contractors WHERE region_id IN (SELECT region_id FROM branches WHERE branch_id=ANY($1)) ORDER BY name`, branches)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c Contractor
		if err = rows.Scan(&c.ID, &c.Name, &c.RegionID, &c.WorkType); err != nil {
			return nil, err
		}
		result = append(result, c)
	}
	return result, rows.Err()
}
func (s Service) Reminders(ctx context.Context, branches []string) ([]Reminder, error) {
	result := []Reminder{}
	rows, err := s.DB.QueryContext(ctx, `SELECT r.reminder_id,w.work_id,w.branch_id,w.title,r.scheduled_on::text,r.status FROM work_reminders r JOIN work_orders w USING(work_id) WHERE w.branch_id=ANY($1) AND w.status NOT IN ('completed','cancelled') AND r.status='pending' ORDER BY r.scheduled_on,r.reminder_id`, branches)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r Reminder
		if err = rows.Scan(&r.ID, &r.WorkID, &r.BranchID, &r.Title, &r.ScheduledOn, &r.Status); err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}
