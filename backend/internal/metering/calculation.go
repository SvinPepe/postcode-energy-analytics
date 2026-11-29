package metering

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

func ptr(s string) *string { return &s }
func monthBounds(period string) (string, string, error) {
	first, err := time.Parse("2006-01", period)
	if err != nil {
		return "", "", ErrInvalid
	}
	return first.AddDate(0, 0, -1).Format(time.DateOnly), first.AddDate(0, 1, -1).Format(time.DateOnly), nil
}

func coverageRank(status string) int {
	switch status {
	case "negative_delta":
		return 2
	case "missing_reading":
		return 1
	default:
		return 0
	}
}

func costStatusRank(status string) int {
	switch status {
	case "incomplete_quantity":
		return 3
	case "tariff_boundary":
		return 2
	case "missing_tariff":
		return 1
	default:
		return 0
	}
}

func aggregateMeters(calc Calculation) (Calculation, error) {
	calc.Coverage = "complete"
	calc.CostStatus = "complete"
	quantity, cost := decimal.Zero, decimal.Zero
	for _, m := range calc.Meters {
		if coverageRank(m.Coverage) > coverageRank(calc.Coverage) {
			calc.Coverage = m.Coverage
		}
		if costStatusRank(m.CostStatus) > costStatusRank(calc.CostStatus) {
			calc.CostStatus = m.CostStatus
		}
		if m.Quantity != nil {
			q, err := decimal.NewFromString(*m.Quantity)
			if err != nil {
				return calc, err
			}
			quantity = quantity.Add(q)
		}
		if m.Cost != nil {
			c, err := decimal.NewFromString(*m.Cost)
			if err != nil {
				return calc, err
			}
			cost = cost.Add(c)
		}
	}
	if calc.Coverage == "complete" {
		calc.Quantity = ptr(quantity.String())
	} else {
		calc.Quantity = nil
	}
	if calc.CostStatus == "complete" {
		calc.Cost = ptr(cost.StringFixed(2))
	} else {
		calc.Cost = nil
	}
	return calc, nil
}

// Read all contributing rows in a single snapshot, including tariff boundaries.
func (s Store) Calculation(ctx context.Context, key Key) (Calculation, error) {
	if key.BranchID == "" || key.ResourceID == "" {
		return Calculation{Key: key, Meters: []Contribution{}}, ErrInvalid
	}
	if _, _, err := monthBounds(key.Period); err != nil {
		return Calculation{Key: key, Meters: []Contribution{}}, err
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return Calculation{Key: key, Meters: []Contribution{}}, err
	}
	defer tx.Rollback()
	calc, err := calculate(ctx, tx, key)
	if err != nil {
		return calc, err
	}
	return calc, tx.Commit()
}

// calculate runs inside the caller's transaction: a read-only snapshot for
// Calculation, or the writing transaction that refreshes monthly_usage.
func calculate(ctx context.Context, tx *sql.Tx, key Key) (Calculation, error) {
	calc := Calculation{Key: key, Coverage: "complete", CostStatus: "complete", Meters: []Contribution{}}
	start, end, err := monthBounds(key.Period)
	if err != nil {
		return calc, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT meter_id,unit FROM meters WHERE branch_id=$1 AND resource_id=$2 ORDER BY meter_id", key.BranchID, key.ResourceID)
	if err != nil {
		return calc, err
	}
	var ids []string
	for rows.Next() {
		var id, unit string
		if err := rows.Scan(&id, &unit); err != nil {
			rows.Close()
			return calc, err
		}
		if calc.Unit != "" && calc.Unit != unit {
			rows.Close()
			return calc, fmt.Errorf("metering: incompatible meter units %q and %q for %s/%s", calc.Unit, unit, key.BranchID, key.ResourceID)
		}
		ids = append(ids, id)
		calc.Unit = unit
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return calc, err
	}
	if len(ids) == 0 {
		return calc, sql.ErrNoRows
	}
	rates, err := loadTariffs(ctx, tx, key, calc.Unit, start, end)
	if err != nil {
		return calc, err
	}
	for _, id := range ids {
		readings, events, err := loadReadings(ctx, tx, id, start, end)
		if err != nil {
			return calc, err
		}
		m, err := calculateMeter(id, readings, rates, start, end, events...)
		if err != nil {
			return calc, err
		}
		calc.Meters = append(calc.Meters, m)
	}
	calc, err = aggregateMeters(calc)
	if err != nil {
		return calc, err
	}
	raw, err := json.Marshal(calc)
	if err != nil {
		return calc, err
	}
	digest := sha256.Sum256(raw)
	calc.ID = fmt.Sprintf("calc-%x", digest[:12])
	return calc, nil
}

func loadReadings(ctx context.Context, tx *sql.Tx, id, start, end string) ([]Reading, []CounterEvent, error) {
	rows, err := tx.QueryContext(ctx, `SELECT r.reading_date::text,r.value::text,e.kind,e.previous_final::text
 FROM readings r LEFT JOIN meter_events e ON (e.meter_id,e.event_date)=(r.meter_id,r.reading_date)
 WHERE r.meter_id=$1 AND r.reading_date BETWEEN $2 AND $3 ORDER BY r.reading_date`, id, start, end)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	list := []Reading{}
	var events []CounterEvent
	for rows.Next() {
		r := Reading{MeterID: id}
		var kind, final sql.NullString
		if err := rows.Scan(&r.Date, &r.Value, &kind, &final); err != nil {
			return nil, nil, err
		}
		list = append(list, r)
		if kind.Valid {
			events = append(events, CounterEvent{MeterID: id, Date: r.Date, Kind: kind.String, PreviousFinal: final.String, NewInitial: r.Value})
		}
	}
	return list, events, rows.Err()
}

func loadTariffs(ctx context.Context, tx *sql.Tx, k Key, unit, start, end string) ([]Tariff, error) {
	rows, err := tx.QueryContext(ctx, `SELECT t.tariff_id,t.rate::text,t.valid_from::text,t.valid_until::text,t.source,t.consumer_category,t.includes_vat
 FROM tariffs t JOIN branches b ON b.region_id=t.region_id
 WHERE b.branch_id=$1 AND t.resource_id=$2 AND t.unit=$3
   AND t.consumer_category=b.consumer_category AND t.includes_vat=b.includes_vat
   AND t.valid_from <= $5::date AND t.valid_until > $4::date+1 ORDER BY t.valid_from,t.tariff_id`, k.BranchID, k.ResourceID, unit, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rates := []Tariff{}
	for rows.Next() {
		var t Tariff
		if err := rows.Scan(&t.ID, &t.Rate, &t.From, &t.Until, &t.Source, &t.Category, &t.IncludesVAT); err != nil {
			return nil, err
		}
		rates = append(rates, t)
	}
	return rates, rows.Err()
}

func calculateMeter(id string, readings []Reading, rates []Tariff, start, end string, events ...CounterEvent) (Contribution, error) {
	m := Contribution{MeterID: id, Readings: readings, Tariffs: rates, Events: events, Coverage: "complete", CostStatus: "complete"}
	if len(readings) < 2 || readings[0].Date != start || readings[len(readings)-1].Date != end {
		m.Coverage = "missing_reading"
		m.CostStatus = "incomplete_quantity"
		return m, nil
	}
	closingValues := make(map[string]string, len(events))
	for _, event := range events {
		closingValues[event.Date] = event.PreviousFinal
	}
	quantity, cost := decimal.Zero, decimal.Zero
	for i := 1; i < len(readings); i++ {
		prev, curr := readings[i-1], readings[i]
		a, err := decimal.NewFromString(prev.Value)
		if err != nil {
			return m, err
		}
		current := curr.Value
		if final, ok := closingValues[curr.Date]; ok {
			current = final
		}
		b, err := decimal.NewFromString(current)
		if err != nil {
			return m, err
		}
		delta := b.Sub(a)
		if delta.IsNegative() {
			m.Coverage = "negative_delta"
			m.CostStatus = "incomplete_quantity"
			return m, nil
		}
		quantity = quantity.Add(delta)
		prevDate, err := time.Parse(time.DateOnly, prev.Date)
		if err != nil {
			return m, err
		}
		firstDay := prevDate.AddDate(0, 0, 1).Format(time.DateOnly)
		// Consumption between end-of-day readings covers (previous date, current date].
		var matches []Tariff
		for _, rate := range rates {
			if rate.From <= curr.Date && rate.Until > firstDay {
				matches = append(matches, rate)
			}
		}
		if len(matches) == 0 {
			if costStatusRank("missing_tariff") > costStatusRank(m.CostStatus) {
				m.CostStatus = "missing_tariff"
			}
			continue
		}
		if len(matches) != 1 || matches[0].From > firstDay || matches[0].Until <= curr.Date {
			if costStatusRank("tariff_boundary") > costStatusRank(m.CostStatus) {
				m.CostStatus = "tariff_boundary"
			}
			continue
		}
		rate, err := decimal.NewFromString(matches[0].Rate)
		if err != nil {
			return m, err
		}
		cost = cost.Add(delta.Mul(rate))
	}
	m.Quantity = ptr(quantity.String())
	if m.CostStatus == "complete" {
		m.Cost = ptr(cost.StringFixed(2))
	}
	return m, nil
}
