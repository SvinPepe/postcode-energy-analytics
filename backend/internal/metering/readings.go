package metering

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"time"

	"github.com/shopspring/decimal"

	"postcode.energy/backend/internal/migrate"
)

var number = regexp.MustCompile(`^(0|[1-9][0-9]{0,14})(\.[0-9]{1,6})?$`)

func normalizeBatch(input []Reading) ([]Reading, error) {
	type readingKey struct {
		meter string
		date  string
	}
	seen := make(map[readingKey]decimal.Decimal, len(input))
	unique := make([]Reading, 0, len(input))
	for _, r := range input {
		if _, err := time.Parse(time.DateOnly, r.Date); err != nil || !number.MatchString(r.Value) {
			return nil, ErrInvalid
		}
		val, err := decimal.NewFromString(r.Value)
		if err != nil {
			return nil, ErrInvalid
		}
		k := readingKey{meter: r.MeterID, date: r.Date}
		if prev, exists := seen[k]; exists {
			if !prev.Equal(val) {
				return nil, ErrConflict
			}
			continue
		}
		seen[k] = val
		unique = append(unique, r)
	}
	sort.SliceStable(unique, func(i, j int) bool {
		if unique[i].MeterID != unique[j].MeterID {
			return unique[i].MeterID < unique[j].MeterID
		}
		return unique[i].Date < unique[j].Date
	})
	return unique, nil
}

const (
	previousReading = `SELECT reading_date::text,value::text FROM readings WHERE meter_id=$1 AND reading_date<$2
	  AND NOT EXISTS (SELECT 1 FROM meter_events WHERE meter_id=$1 AND event_date=$2)
	  ORDER BY reading_date DESC LIMIT 1`
	nextReading = `SELECT r.reading_date::text,COALESCE(e.previous_final,r.value)::text FROM readings r
	  LEFT JOIN meter_events e ON (e.meter_id,e.event_date)=(r.meter_id,r.reading_date)
	  WHERE r.meter_id=$1 AND r.reading_date>$2 ORDER BY r.reading_date LIMIT 1`
)

func checkNeighbor(ctx context.Context, tx *sql.Tx, query, meter, date, value string) error {
	var day, raw string
	err := tx.QueryRowContext(ctx, query, meter, date).Scan(&day, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	candidate, err := decimal.NewFromString(value)
	if err != nil {
		return ErrInvalid
	}
	neighbor, err := decimal.NewFromString(raw)
	if err != nil {
		return err
	}
	if (query == previousReading && candidate.LessThan(neighbor)) || (query == nextReading && candidate.GreaterThan(neighbor)) {
		return fmt.Errorf("%w: на %s записано %s, введено %s", ErrOrder, day, raw, value)
	}
	return nil
}

var (
	errUnknownMeter = fmt.Errorf("%w: прибор не найден в отделении", ErrInvalid)
	errWrongUnit    = fmt.Errorf("%w: неверная единица измерения", ErrInvalid)
)

func lockMeter(ctx context.Context, tx *sql.Tx, branch, meterID string) (meter, unit, resource string, err error) {
	err = tx.QueryRowContext(ctx, "SELECT meter_id,unit,resource_id FROM meters WHERE branch_id=$1 AND meter_id=$2 FOR UPDATE",
		branch, meterID).Scan(&meter, &unit, &resource)
	if errors.Is(err, sql.ErrNoRows) {
		err = errUnknownMeter
	}
	return
}

func existingReading(ctx context.Context, tx *sql.Tx, r Reading) (old sql.NullString, same bool, err error) {
	err = tx.QueryRowContext(ctx, "SELECT value::text,value=$3::numeric FROM readings WHERE meter_id=$1 AND reading_date=$2",
		r.MeterID, r.Date, r.Value).Scan(&old, &same)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return
}

func persistReading(ctx context.Context, tx *sql.Tx, r Reading, old sql.NullString, author string) error {
	query := "INSERT INTO readings VALUES ($1,$2,$3)"
	if old.Valid {
		query = "UPDATE readings SET value=$3 WHERE meter_id=$1 AND reading_date=$2"
	}
	if _, err := tx.ExecContext(ctx, query, r.MeterID, r.Date, r.Value); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO reading_revisions(meter_id,reading_date,old_value,new_value,changed_by) VALUES ($1,$2,$3,$4,NULLIF($5,'')::uuid)",
		r.MeterID, r.Date, old, r.Value, author)
	return err
}

func readingKeys(branch, resource, date string) ([]Key, error) {
	periods, err := affectedPeriods(date)
	if err != nil {
		return nil, err
	}
	keys := make([]Key, 0, len(periods))
	for _, p := range periods {
		keys = append(keys, Key{BranchID: branch, ResourceID: resource, Period: p})
	}
	return keys, nil
}

type readingStatus string

const (
	inserted  readingStatus = "inserted"
	unchanged readingStatus = "unchanged"
	updated   readingStatus = "updated"
)

func (result *ImportResult) count(status readingStatus) {
	switch status {
	case inserted:
		result.Inserted++
	case unchanged:
		result.Unchanged++
	case updated:
		result.Updated++
	}
}

func saveReading(ctx context.Context, tx *sql.Tx, author, branch string, r Reading, replace bool) (readingStatus, []Key, error) {
	meter, unit, resource, err := lockMeter(ctx, tx, branch, r.MeterID)
	if err != nil {
		return "", nil, err
	}
	if r.importUnit != "" && unit != unitID(r.importUnit) {
		return "", nil, errWrongUnit
	}
	r.MeterID = meter
	old, same, err := existingReading(ctx, tx, r)
	switch {
	case err != nil:
		return "", nil, err
	case same:
		return unchanged, nil, nil
	case old.Valid && !replace:
		return "", nil, ErrConflict
	}
	for _, query := range []string{previousReading, nextReading} {
		if err := checkNeighbor(ctx, tx, query, meter, r.Date, r.Value); err != nil {
			return "", nil, err
		}
	}
	keys, err := readingKeys(branch, resource, r.Date)
	if err != nil {
		return "", nil, err
	}
	if err := persistReading(ctx, tx, r, old, author); err != nil {
		return "", nil, err
	}
	if old.Valid {
		return updated, keys, nil
	}
	return inserted, keys, nil
}

func (s Store) writeTransaction(ctx context.Context, write func(*sql.Tx) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, migrate.WriteLock); err != nil {
		return err
	}
	if err := write(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Record stores readings atomically, with a revision and refreshed monthly
// results for every inserted or changed reading.
func (s Store) Record(ctx context.Context, author, branch string, input []Reading, replace bool) (ImportResult, error) {
	var result ImportResult
	records, err := normalizeBatch(input)
	if err != nil {
		return result, err
	}
	err = s.writeTransaction(ctx, func(tx *sql.Tx) error {
		var changed []Key
		for _, r := range records {
			status, keys, err := saveReading(ctx, tx, author, branch, r, replace)
			if err != nil {
				return err
			}
			result.count(status)
			changed = append(changed, keys...)
		}
		return refresh(ctx, tx, changed)
	})
	if err != nil {
		return ImportResult{}, err
	}
	return result, nil
}
