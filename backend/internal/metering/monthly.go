package metering

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"time"
)

// MonthlyUsage is the stored result of one calculation. Network views and
// history read these rows; the per-meter breakdown stays in Calculation.
type MonthlyUsage struct {
	Key
	Unit          string  `json:"unit"`
	Quantity      *string `json:"quantity"`
	Cost          *string `json:"cost_rub"`
	Coverage      string  `json:"coverage"`
	CostStatus    string  `json:"cost_status"`
	CalculationID string  `json:"calculation_id"`
	AreaM2        string  `json:"area_m2"`
	PerM2         *string `json:"quantity_per_m2"`
}

// affectedPeriods lists the months whose calculation reads a reading taken at
// the end of date: its own month and, for a month-end reading, the next one.
func affectedPeriods(date string) ([]string, error) {
	day, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return nil, ErrInvalid
	}
	own, next := day.Format("2006-01"), day.AddDate(0, 0, 1).Format("2006-01")
	if own == next {
		return []string{own}, nil
	}
	return []string{own, next}, nil
}

// refresh recalculates the given months in the caller's transaction, so the
// stored rows change together with the readings or tariffs behind them.
func refresh(ctx context.Context, tx *sql.Tx, keys []Key) error {
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.BranchID != b.BranchID {
			return a.BranchID < b.BranchID
		}
		if a.ResourceID != b.ResourceID {
			return a.ResourceID < b.ResourceID
		}
		return a.Period < b.Period
	})
	for i, k := range keys {
		if i > 0 && k == keys[i-1] {
			continue
		}
		calc, err := calculate(ctx, tx, k)
		if errors.Is(err, sql.ErrNoRows) {
			if _, err := tx.ExecContext(ctx, "DELETE FROM monthly_usage WHERE branch_id=$1 AND resource_id=$2 AND period=$3", k.BranchID, k.ResourceID, k.Period); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO monthly_usage(branch_id,resource_id,period,unit,quantity,cost_rub,coverage,cost_status,calculation_id)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
 ON CONFLICT (branch_id,resource_id,period) DO UPDATE SET unit=excluded.unit, quantity=excluded.quantity, cost_rub=excluded.cost_rub,
   coverage=excluded.coverage, cost_status=excluded.cost_status, calculation_id=excluded.calculation_id, updated_at=now()`,
			k.BranchID, k.ResourceID, k.Period, calc.Unit, calc.Quantity, calc.Cost, calc.Coverage, calc.CostStatus, calc.ID)
		if err != nil {
			return err
		}
	}
	return nil
}

// RefreshAll rebuilds monthly_usage from all readings. Bootstrap and the demo
// reset call it after loading seeds, archive data or tariffs.
func RefreshAll(ctx context.Context, tx *sql.Tx) error {
	keys, err := monthlyKeys(ctx, tx, `SELECT DISTINCT m.branch_id, m.resource_id, to_char(d.day, 'YYYY-MM')
 FROM readings r JOIN meters m USING (meter_id)
 CROSS JOIN LATERAL (VALUES (r.reading_date), (r.reading_date + 1)) AS d(day)`)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM monthly_usage"); err != nil {
		return err
	}
	return refresh(ctx, tx, keys)
}

// RefreshBranch reprices stored months after a change to the branch's tariff
// attributes. The caller holds the write lock and owns the transaction.
func RefreshBranch(ctx context.Context, tx *sql.Tx, branch string) error {
	keys, err := monthlyKeys(ctx, tx, `SELECT branch_id,resource_id,period FROM monthly_usage WHERE branch_id=$1`, branch)
	if err != nil {
		return err
	}
	return refresh(ctx, tx, keys)
}

func monthlyKeys(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]Key, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []Key
	for rows.Next() {
		var k Key
		if err := rows.Scan(&k.BranchID, &k.ResourceID, &k.Period); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

const monthlyColumns = `u.branch_id,u.resource_id,u.period,u.unit,u.quantity::text,u.cost_rub::text,u.coverage,u.cost_status,u.calculation_id,
 b.area_m2::text, round(u.quantity / b.area_m2, 4)::text`

func scanMonthly(rows *sql.Rows) ([]MonthlyUsage, error) {
	defer rows.Close()
	list := []MonthlyUsage{}
	for rows.Next() {
		var u MonthlyUsage
		if err := rows.Scan(&u.BranchID, &u.ResourceID, &u.Period, &u.Unit, &u.Quantity, &u.Cost, &u.Coverage, &u.CostStatus, &u.CalculationID, &u.AreaM2, &u.PerM2); err != nil {
			return nil, err
		}
		list = append(list, u)
	}
	return list, rows.Err()
}

func validPeriod(p string) bool {
	_, err := time.Parse("2006-01", p)
	return err == nil
}

// Usage returns one stored month for every listed branch, ordered by branch.
func (s Store) Usage(ctx context.Context, branches []string, resource, period string) ([]MonthlyUsage, error) {
	if resource == "" || !validPeriod(period) {
		return nil, ErrInvalid
	}
	if len(branches) == 0 {
		return []MonthlyUsage{}, nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+monthlyColumns+`
 FROM monthly_usage u JOIN branches b USING (branch_id)
 WHERE u.branch_id = ANY($1) AND u.resource_id=$2 AND u.period=$3 ORDER BY u.branch_id`, branches, resource, period)
	if err != nil {
		return nil, err
	}
	return scanMonthly(rows)
}

// History returns stored months of one branch from..to inclusive, oldest first.
func (s Store) History(ctx context.Context, branch, resource, from, to string) ([]MonthlyUsage, error) {
	if branch == "" || resource == "" || !validPeriod(from) || !validPeriod(to) || from > to {
		return nil, ErrInvalid
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+monthlyColumns+`
 FROM monthly_usage u JOIN branches b USING (branch_id)
 WHERE u.branch_id=$1 AND u.resource_id=$2 AND u.period BETWEEN $3 AND $4 ORDER BY u.period`, branch, resource, from, to)
	if err != nil {
		return nil, err
	}
	return scanMonthly(rows)
}
