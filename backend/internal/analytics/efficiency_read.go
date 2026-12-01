package analytics

// Read-only preparation for #30. No HTTP route uses this service yet.
import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"postcode.energy/backend/internal/registry"
)

var errEfficiencyScope = errors.New("efficiency: branch outside authorized scope")

type efficiencyReadService struct {
	DB *sql.DB
	// Optional adapter to #32's trusted confirmation store. The final argument
	// is the calculation ID read from PostgreSQL, never supplied by a model.
	zeroConfirmed func(context.Context, string, string, string, string) (bool, error)
}
type efficiencyReadResult struct {
	Status        string
	Estimate      *efficiencyEstimate
	Quantity      *string
	Unit          string
	CalculationID string
}

func efficiencyNullable(value sql.NullFloat64) *float64 {
	if !value.Valid {
		return nil
	}
	copy := value.Float64
	return &copy
}

func (s efficiencyReadService) read(ctx context.Context, scope []string, branch, resource, period string, baselineYear int) (efficiencyReadResult, error) {
	result := efficiencyReadResult{Status: "missing_usage"}
	// Check scope before any SQL, including weather, meter and branch metadata.
	// Callers must obtain this scope from the current server-side Actor.
	if !slices.Contains(scope, branch) {
		return result, errEfficiencyScope
	}
	month, err := time.Parse("2006-01", period)
	resource = efficiencyResource(resource)
	if err != nil || !registry.ValidCode(branch) || len(efficiencyFeatures(resource, "electric")) == 0 || baselineYear < 2000 || baselineYear >= month.Year() {
		return result, errEfficiencyInput
	}
	// A single statement gives a consistent read snapshot. All joins are anchored
	// to the authorized branch. Stored usage is accepted only when EVERY current
	// meter has both boundary readings; adding a meter cannot reuse a stale
	// historical aggregate and silently claim an unchanged meter set.
	rows, err := s.DB.QueryContext(ctx, `SELECT u.period,u.unit,u.coverage,u.quantity::text,u.calculation_id,
 COALESCE(d.heating_type,''),a.open_hours,a.visitors,w.hdd18,w.cdd22,w.mean_temperature_c,
 COALESCE((SELECT json_agg(m.meter_id ORDER BY m.meter_id)::text FROM meters m
 WHERE m.branch_id=u.branch_id AND m.resource_id=u.resource_id
 AND EXISTS(SELECT 1 FROM readings p WHERE p.meter_id=m.meter_id
   AND p.reading_date=(to_date(u.period,'YYYY-MM')-interval '1 day')::date)
 AND EXISTS(SELECT 1 FROM readings n WHERE n.meter_id=m.meter_id
   AND n.reading_date=(to_date(u.period,'YYYY-MM')+interval '1 month - 1 day')::date)), '[]'),
 (SELECT count(*) FROM meters m WHERE m.branch_id=u.branch_id AND m.resource_id=u.resource_id),
 EXISTS(SELECT 1 FROM meters m WHERE m.branch_id=u.branch_id AND m.resource_id=u.resource_id AND m.unit<>u.unit)
 FROM branches b JOIN monthly_usage u ON u.branch_id=b.branch_id
 LEFT JOIN branch_details d ON d.branch_id=b.branch_id
 LEFT JOIN monthly_attendance a ON a.branch_id=b.branch_id AND a.period=u.period
 LEFT JOIN monthly_weather w ON w.region_id=b.region_id AND w.period=u.period
 WHERE b.branch_id=$1 AND u.resource_id=$2 AND (u.period BETWEEN $3 AND $4 OR u.period=$5)
 ORDER BY u.period`, branch, resource, fmt.Sprintf("%04d-01", baselineYear), fmt.Sprintf("%04d-12", baselineYear), period)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	history := []efficiencyObservation{}
	var current *efficiencyObservation
	var heating string
	for rows.Next() {
		row := efficiencyObservation{BranchID: branch, ResourceID: resource}
		var quantity sql.NullString
		var hours, visitors, hdd, cdd, mean sql.NullFloat64
		var metersJSON string
		var calculationID string
		var meterCount int
		var mixedUnits bool
		if err := rows.Scan(&row.Period, &row.Unit, &row.Coverage, &quantity, &calculationID, &heating, &hours, &visitors, &hdd, &cdd, &mean, &metersJSON, &meterCount, &mixedUnits); err != nil {
			return result, err
		}
		if err := json.Unmarshal([]byte(metersJSON), &row.Meters); err != nil {
			return result, err
		}
		if meterCount == 0 || meterCount != len(row.Meters) || mixedUnits {
			row.Coverage = "incomplete_meter_set"
		}
		if quantity.Valid {
			value, err := strconv.ParseFloat(quantity.String, 64)
			if err != nil || !finiteEfficiency(value) || value < 0 {
				row.Coverage = "invalid_quantity"
			} else {
				row.Quantity = &value
			}
		}
		row.Hours, row.Visitors = efficiencyNullable(hours), efficiencyNullable(visitors)
		row.HDD, row.CDD, row.Mean = efficiencyNullable(hdd), efficiencyNullable(cdd), efficiencyNullable(mean)
		if row.Period == period {
			copy := row
			current = &copy
			result.Unit = row.Unit
			result.CalculationID = calculationID
			if quantity.Valid && row.Coverage == "complete" {
				text := quantity.String
				result.Quantity = &text
			}
		} else {
			history = append(history, row)
		}
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	if err := rows.Close(); err != nil {
		return result, err
	}
	if current == nil {
		return result, nil
	}
	// A measured zero stays visible as an exact quantity, but cannot be a
	// perfect efficiency score while #32's confirmation workflow is pending.
	if current.Coverage == "complete" && current.Quantity != nil && *current.Quantity == 0 {
		result.Status = "unconfirmed_zero"
		if s.zeroConfirmed != nil && result.CalculationID != "" {
			confirmed, err := s.zeroConfirmed(ctx, branch, resource, period, result.CalculationID)
			if err != nil {
				return result, err
			}
			if confirmed {
				result.Status = "confirmed_zero"
			}
		}
		return result, nil
	}
	model, err := fitEfficiencyModel(history, heating)
	if err != nil {
		result.Status = "insufficient_baseline"
		return result, nil
	}
	estimate, err := model.estimate(*current)
	if err != nil {
		result.Status = "incomplete_current_data"
		return result, nil
	}
	result.Status, result.Estimate = estimate.Status, &estimate
	return result, nil
}
