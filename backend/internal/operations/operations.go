package operations

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"postcode.energy/backend/internal/analytics"
	"postcode.energy/backend/internal/metering"
	"postcode.energy/backend/internal/migrate"
)

//go:embed schema.sql
var Schema string

//go:embed migrations/*.sql
var migrationFiles embed.FS

var Migrations = migrate.MustLoad("operations", migrationFiles)

type Work struct {
	ID       string          `json:"work_id"`
	BranchID string          `json:"branch_id"`
	AlertID  string          `json:"alert_id"`
	Basis    analytics.Alert `json:"original_basis"`
	Current  metering.Key    `json:"current_calculation_ref"`
	Status   string          `json:"status"`
	Assignee *string         `json:"assignee"`
	DueDate  *string         `json:"due_date"`
}

type Manager interface {
	List(context.Context, string) ([]Work, error)
	ListBranches(context.Context, []string) ([]Work, error)
	Get(context.Context, string, string) (Work, error)
	Request(context.Context, metering.Key, string) (Work, error)
	Assign(context.Context, string, string, string, string) (Work, error)
}

type Service struct {
	DB       *sql.DB
	Insights analytics.Reader
}

const columns = "work_id,branch_id,alert_id,original_basis,status,assignee,due_date::text"

func scan(row interface{ Scan(...any) error }) (Work, error) {
	var w Work
	var raw []byte
	err := row.Scan(&w.ID, &w.BranchID, &w.AlertID, &raw, &w.Status, &w.Assignee, &w.DueDate)
	if err != nil {
		return w, err
	}
	err = json.Unmarshal(raw, &w.Basis)
	w.Current = w.Basis.Key
	return w, err
}

func (s Service) List(ctx context.Context, branch string) ([]Work, error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT "+columns+" FROM work_orders WHERE branch_id=$1 ORDER BY work_id", branch)
	if err != nil {
		return nil, err
	}
	return collect(rows)
}

// ListBranches is the journal across every branch the actor can open.
func (s Service) ListBranches(ctx context.Context, branches []string) ([]Work, error) {
	if len(branches) == 0 {
		return []Work{}, nil
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT "+columns+" FROM work_orders WHERE branch_id = ANY($1) ORDER BY branch_id, work_id", branches)
	if err != nil {
		return nil, err
	}
	return collect(rows)
}

func collect(rows *sql.Rows) ([]Work, error) {
	defer rows.Close()
	list := []Work{}
	for rows.Next() {
		w, err := scan(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, w)
	}
	return list, rows.Err()
}

func (s Service) Get(ctx context.Context, branch, id string) (Work, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Work{}, metering.ErrInvalid
	}
	return scan(s.DB.QueryRowContext(ctx, "SELECT "+columns+" FROM work_orders WHERE branch_id=$1 AND work_id=$2::uuid", branch, id))
}

func (s Service) Request(ctx context.Context, k metering.Key, alertID string) (Work, error) {
	if k.BranchID == "" || k.ResourceID == "" || k.Period == "" || alertID != analytics.AlertID(k) {
		return Work{}, metering.ErrInvalid
	}
	existing, err := scan(s.DB.QueryRowContext(ctx, "SELECT "+columns+" FROM work_orders WHERE branch_id=$1 AND alert_id=$2", k.BranchID, alertID))
	if !errors.Is(err, sql.ErrNoRows) {
		return existing, err
	}
	alerts, err := s.Insights.Alerts(ctx, k)
	if err != nil {
		return Work{}, err
	}
	for _, a := range alerts {
		if a.ID != alertID {
			continue
		}
		if a.Queue != "check_consumption" {
			return Work{}, metering.ErrInvalid
		}
		raw, err := json.Marshal(a)
		if err != nil {
			return Work{}, err
		}
		return scan(s.DB.QueryRowContext(ctx, `INSERT INTO work_orders(work_id,branch_id,alert_id,original_basis) VALUES (gen_random_uuid(),$1,$2,$3)
   ON CONFLICT(alert_id) DO UPDATE SET alert_id=excluded.alert_id RETURNING `+columns, k.BranchID, alertID, string(raw)))
	}
	return Work{}, sql.ErrNoRows
}

func (s Service) Assign(ctx context.Context, branch, id, assignee, date string) (Work, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Work{}, metering.ErrInvalid
	}
	if _, err := time.Parse(time.DateOnly, date); err != nil || strings.TrimSpace(assignee) == "" {
		return Work{}, metering.ErrInvalid
	}
	return scan(s.DB.QueryRowContext(ctx, "UPDATE work_orders SET assignee=$3,due_date=$4,status='assigned' WHERE branch_id=$1 AND work_id=$2::uuid RETURNING "+columns, branch, id, strings.TrimSpace(assignee), date))
}
