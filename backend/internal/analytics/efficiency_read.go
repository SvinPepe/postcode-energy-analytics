package analytics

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
	Cost          *string
	Unit          string
	CalculationID string
	Factors       []string
}

type efficiencyReadInput struct {
	history []efficiencyObservation
	current *efficiencyObservation
	heating string
	result  efficiencyReadResult
}

type meteredResource struct {
	branch, resource string
}

func efficiencyNullable(value sql.NullFloat64) *float64 {
	if !value.Valid {
		return nil
	}
	copy := value.Float64
	return &copy
}

func (s efficiencyReadService) read(ctx context.Context, scope []string, branch, resource, period string, baselineYear int) (efficiencyReadResult, error) {
	// Check scope before any SQL, including weather, meter and branch metadata.
	// Callers must obtain this scope from the current server-side Actor.
	if !slices.Contains(scope, branch) {
		return efficiencyReadResult{}, errEfficiencyScope
	}
	if !registry.ValidCode(branch) {
		return efficiencyReadResult{}, errEfficiencyInput
	}
	results, err := s.readMany(ctx, []string{branch}, resource, period, baselineYear)
	return results[branch], err
}

func (s efficiencyReadService) readMany(ctx context.Context, scope []string, resource, period string, baselineYear int) (map[string]efficiencyReadResult, error) {
	resource = efficiencyResource(resource)
	if len(efficiencyFeatures(resource, "electric")) == 0 {
		return nil, errEfficiencyInput
	}
	metered, err := s.readMetered(ctx, scope, resource, period, baselineYear)
	if err != nil {
		return nil, err
	}
	results := make(map[string]efficiencyReadResult, len(scope))
	for _, branch := range scope {
		reading, ok := metered[meteredResource{branch, resource}]
		if !ok {
			reading.Status = "missing_usage"
		}
		results[branch] = reading
	}
	return results, nil
}

func (s efficiencyReadService) readMetered(ctx context.Context, scope []string, filterResource, period string, baselineYear int) (map[meteredResource]efficiencyReadResult, error) {
	month, err := time.Parse("2006-01", period)
	if err != nil || baselineYear < 2000 || baselineYear >= month.Year() {
		return nil, errEfficiencyInput
	}
	results := make(map[meteredResource]efficiencyReadResult, len(scope))
	if len(scope) == 0 {
		return results, nil
	}
	// A single statement gives a consistent read snapshot. All joins are anchored
	// to the authorized branch. Stored usage is accepted only when EVERY current
	// meter has both boundary readings; adding a meter cannot reuse a stale
	// historical aggregate and silently claim an unchanged meter set.
	rows, err := s.DB.QueryContext(ctx, `WITH scoped_meters AS (
 SELECT branch_id,resource_id,count(*) AS meter_count FROM meters
 WHERE branch_id=ANY($1) AND ($2='' OR resource_id=$2)
 GROUP BY branch_id,resource_id
 )
 SELECT b.branch_id,m.resource_id,COALESCE(u.period,''),COALESCE(u.unit,''),COALESCE(u.coverage,''),u.quantity::text,COALESCE(u.calculation_id,''),
 CASE WHEN u.cost_status='complete' THEN u.cost_rub::text END,
 COALESCE(d.heating_type,''),a.open_hours,a.visitors,w.hdd18,w.cdd22,w.mean_temperature_c,
 COALESCE((SELECT json_agg(m.meter_id ORDER BY m.meter_id)::text FROM meters m
 WHERE m.branch_id=u.branch_id AND m.resource_id=u.resource_id
 AND EXISTS(SELECT 1 FROM readings p WHERE p.meter_id=m.meter_id
   AND p.reading_date=(to_date(u.period,'YYYY-MM')-interval '1 day')::date)
 AND EXISTS(SELECT 1 FROM readings n WHERE n.meter_id=m.meter_id
   AND n.reading_date=(to_date(u.period,'YYYY-MM')+interval '1 month - 1 day')::date)), '[]'),
 m.meter_count,
 EXISTS(SELECT 1 FROM meters m WHERE m.branch_id=u.branch_id AND m.resource_id=u.resource_id AND m.unit<>u.unit)
 FROM scoped_meters m JOIN branches b USING(branch_id)
 LEFT JOIN monthly_usage u ON u.branch_id=b.branch_id AND u.resource_id=m.resource_id
  AND (u.period BETWEEN $3 AND $4 OR u.period=$5)
 LEFT JOIN branch_details d ON d.branch_id=b.branch_id
 LEFT JOIN monthly_attendance a ON a.branch_id=b.branch_id AND a.period=u.period
 LEFT JOIN monthly_weather w ON w.region_id=b.region_id AND w.period=u.period
 ORDER BY b.branch_id,m.resource_id,u.period`, scope, filterResource, fmt.Sprintf("%04d-01", baselineYear), fmt.Sprintf("%04d-12", baselineYear), period)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	inputs := make(map[meteredResource]*efficiencyReadInput, len(scope))
	for rows.Next() {
		var row efficiencyObservation
		var quantity, cost sql.NullString
		var hours, visitors, hdd, cdd, mean sql.NullFloat64
		var metersJSON, calculationID, heating string
		var meterCount int
		var mixedUnits bool
		if err := rows.Scan(&row.BranchID, &row.ResourceID, &row.Period, &row.Unit, &row.Coverage, &quantity, &calculationID, &cost, &heating, &hours, &visitors, &hdd, &cdd, &mean, &metersJSON, &meterCount, &mixedUnits); err != nil {
			return nil, err
		}
		key := meteredResource{row.BranchID, row.ResourceID}
		input := inputs[key]
		if input == nil {
			input = &efficiencyReadInput{heating: heating}
			inputs[key] = input
		}
		if row.Period == "" {
			continue
		}
		if err := json.Unmarshal([]byte(metersJSON), &row.Meters); err != nil {
			return nil, err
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
			input.current = &copy
			input.result.Unit = row.Unit
			input.result.CalculationID = calculationID
			if quantity.Valid && row.Coverage == "complete" {
				input.result.Quantity = &quantity.String
				if cost.Valid {
					input.result.Cost = &cost.String
				}
			}
		} else {
			input.history = append(input.history, row)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for key, input := range inputs {
		if input.current == nil {
			results[key] = efficiencyReadResult{Status: "missing_usage"}
			continue
		}
		result, err := s.evaluate(ctx, input)
		if err != nil {
			return nil, err
		}
		results[key] = result
	}
	return results, nil
}

func (s efficiencyReadService) evaluate(ctx context.Context, input *efficiencyReadInput) (efficiencyReadResult, error) {
	current, result := input.current, input.result
	// A measured zero stays visible as an exact quantity, but cannot be a
	// perfect efficiency score while #32's confirmation workflow is pending.
	if current.Coverage == "complete" && current.Quantity != nil && *current.Quantity == 0 {
		result.Status = "unconfirmed_zero"
		if s.zeroConfirmed != nil && result.CalculationID != "" {
			confirmed, err := s.zeroConfirmed(ctx, current.BranchID, current.ResourceID, current.Period, result.CalculationID)
			if err != nil {
				return result, err
			}
			if confirmed {
				result.Status = "confirmed_zero"
			}
		}
		return result, nil
	}
	model, err := fitEfficiencyModel(input.history, input.heating)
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
	result.Factors = model.names
	return result, nil
}
