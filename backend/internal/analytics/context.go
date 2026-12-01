package analytics

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"postcode.energy/backend/internal/metering"
)

// DBContext loads branch confirmations, recent completed repairs, and
// period operational context without altering Database.Compare queries.
type DBContext struct{ DB *sql.DB }

func (c DBContext) BranchContext(ctx context.Context, current metering.Calculation) (BranchContext, error) {
	var out BranchContext
	if c.DB == nil {
		return out, nil
	}
	monthStart, err := time.Parse("2006-01", current.Period)
	if err != nil {
		return out, nil
	}
	monthEnd := monthStart.AddDate(0, 1, -1).Format(time.DateOnly)

	var status, note, resolvedDate string
	err = c.DB.QueryRowContext(ctx, `SELECT status, resolution_note, COALESCE(to_char(resolved_at AT TIME ZONE 'Europe/Moscow', 'YYYY-MM-DD'), '')
 FROM branch_clarifications
 WHERE branch_id=$1 AND resource_id=$2 AND period=$3 AND calculation_id=$4`,
		current.BranchID, current.ResourceID, current.Period, current.ID).Scan(&status, &note, &resolvedDate)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	if err == nil {
		switch status {
		case "confirmed_zero":
			out.ZeroConfirmed = true
			out.Notes = append(out.Notes, BranchContextNote{
				Kind:   "confirmed_zero",
				Period: current.Period,
				Title:  "Нулевой расход подтверждён сотрудником объекта",
				Detail: note,
				Date:   resolvedDate,
			})
		case "confirmed_context":
			out.Notes = append(out.Notes, BranchContextNote{
				Kind:   "confirmed_context",
				Period: current.Period,
				Title:  "Пояснение сотрудника объекта по режиму работы",
				Detail: note,
				Date:   resolvedDate,
			})
		case "escalated":
			out.Notes = append(out.Notes, BranchContextNote{
				Kind:   "escalated",
				Period: current.Period,
				Title:  "Обращение передано в службу эксплуатации",
				Detail: note,
				Date:   resolvedDate,
			})
		}
	}

	var attCtx string
	err = c.DB.QueryRowContext(ctx, `SELECT context FROM monthly_attendance WHERE branch_id=$1 AND period=$2 AND context <> ''`,
		current.BranchID, current.Period).Scan(&attCtx)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	if err == nil && attCtx != "" {
		out.Notes = append(out.Notes, BranchContextNote{
			Kind:   "attendance_context",
			Period: current.Period,
			Title:  "Контекст месяца (посещаемость/режим)",
			Detail: attCtx,
		})
	}

	rows, err := c.DB.QueryContext(ctx, `SELECT COALESCE(NULLIF(w.title,''), COALESCE(wt.name, w.work_type, 'Работа')), w.result, w.completed_on::text
 FROM work_orders w
 LEFT JOIN work_types wt USING (work_type)
 WHERE w.branch_id=$1 AND w.status='completed' AND w.work_type IN ('repair', 'maintenance')
   AND w.completed_on IS NOT NULL
   AND w.completed_on BETWEEN ($2::date - INTERVAL '90 days') AND $3::date
 ORDER BY w.completed_on DESC, w.work_id DESC LIMIT 3`,
		current.BranchID, monthStart.Format(time.DateOnly), monthEnd)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var title, detail, completed string
		if err := rows.Scan(&title, &detail, &completed); err != nil {
			return out, err
		}
		out.Notes = append(out.Notes, BranchContextNote{
			Kind:   "recent_repair",
			Title:  "Недавняя работа: " + title,
			Detail: detail,
			Date:   completed,
		})
	}
	return out, rows.Err()
}
