package metering

import (
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"postcode.energy/backend/internal/migrate"
)

var number = regexp.MustCompile(`^(0|[1-9][0-9]{0,14})(\.[0-9]{1,6})?$`)

// Import accepts the archive's CSV layout. Branch membership is also checked
// against the meter in PostgreSQL for every row, including manual entries.
func ParseCSV(r io.Reader, branch string) ([]Reading, error) {
	csvReader := csv.NewReader(r)
	header, err := csvReader.Read()
	if err != nil || len(header) != 5 {
		return nil, ErrInvalid
	}
	header[0] = strings.TrimPrefix(header[0], "\uFEFF")
	if strings.Join(header, ",") != "branch_id,meter_id,reading_date,reading_value,unit" {
		return nil, ErrInvalid
	}
	var result []Reading
	for {
		line, err := csvReader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil || len(line) != 5 || line[0] != branch || line[4] == "" || len(result) >= 10000 {
			return nil, ErrInvalid
		}
		result = append(result, Reading{MeterID: line[1], Date: line[2], Value: line[3], importUnit: line[4]})
	}
	if len(result) == 0 {
		return nil, ErrInvalid
	}
	return result, nil
}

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
	previousReading = "SELECT reading_date::text,value::text FROM readings WHERE meter_id=$1 AND reading_date<$2 ORDER BY reading_date DESC LIMIT 1"
	nextReading     = "SELECT reading_date::text,value::text FROM readings WHERE meter_id=$1 AND reading_date>$2 ORDER BY reading_date LIMIT 1"
)

// checkOrder keeps cumulative readings non-decreasing around the new value.
// Meter replacement or reset needs its own flow instead of a silent drop.
func checkOrder(ctx context.Context, tx *sql.Tx, meter, date, value string) error {
	v, err := decimal.NewFromString(value)
	if err != nil {
		return ErrInvalid
	}
	for _, q := range []string{previousReading, nextReading} {
		var day, raw string
		err := tx.QueryRowContext(ctx, q, meter, date).Scan(&day, &raw)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		neighbor, err := decimal.NewFromString(raw)
		if err != nil {
			return err
		}
		if (q == previousReading && v.LessThan(neighbor)) || (q == nextReading && v.GreaterThan(neighbor)) {
			return fmt.Errorf("%w: на %s записано %s, введено %s", ErrOrder, day, raw, value)
		}
	}
	return nil
}

// Record stores readings atomically, writes one revision per inserted or
// changed value and refreshes the stored months those readings bound.
// author is the FastSchema user ID; empty means a system import.
func (s Store) Record(ctx context.Context, author, branch string, input []Reading, replace bool) (ImportResult, error) {
	var result ImportResult
	records, err := normalizeBatch(input)
	if err != nil {
		return result, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, migrate.WriteLock); err != nil {
		return result, err
	}
	var changed []Key
	for _, r := range records {
		var meter, unit, resource string
		err = tx.QueryRowContext(ctx, "SELECT meter_id,unit,resource_id FROM meters WHERE branch_id=$1 AND meter_id=$2 FOR UPDATE", branch, r.MeterID).Scan(&meter, &unit, &resource)
		if errors.Is(err, sql.ErrNoRows) {
			return result, ErrInvalid
		}
		if err != nil {
			return result, err
		}
		if r.importUnit != "" && unit != r.importUnit {
			return result, ErrInvalid
		}
		var old sql.NullString
		var same bool
		err = tx.QueryRowContext(ctx, "SELECT value::text,value=$3::numeric FROM readings WHERE meter_id=$1 AND reading_date=$2", meter, r.Date, r.Value).Scan(&old, &same)
		exists := err == nil
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return result, err
		case same:
			result.Unchanged++
			continue
		case !replace:
			return result, ErrConflict
		}
		if err := checkOrder(ctx, tx, meter, r.Date, r.Value); err != nil {
			return result, err
		}
		if exists {
			_, err = tx.ExecContext(ctx, "UPDATE readings SET value=$3 WHERE meter_id=$1 AND reading_date=$2", meter, r.Date, r.Value)
			result.Updated++
		} else {
			_, err = tx.ExecContext(ctx, "INSERT INTO readings VALUES ($1,$2,$3)", meter, r.Date, r.Value)
			result.Inserted++
		}
		if err != nil {
			return result, err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO reading_revisions(meter_id,reading_date,old_value,new_value,changed_by) VALUES ($1,$2,$3,$4,NULLIF($5,'')::uuid)",
			meter, r.Date, old, r.Value, author)
		if err != nil {
			return result, err
		}
		periods, err := affectedPeriods(r.Date)
		if err != nil {
			return result, err
		}
		for _, p := range periods {
			changed = append(changed, Key{BranchID: branch, ResourceID: resource, Period: p})
		}
	}
	if err := refresh(ctx, tx, changed); err != nil {
		return result, err
	}
	return result, tx.Commit()
}
