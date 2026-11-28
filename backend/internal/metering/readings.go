package metering

import (
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/shopspring/decimal"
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

func (s Store) Record(ctx context.Context, branch string, input []Reading, replace bool) (ImportResult, error) {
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
	for _, r := range records {
		var meter, unit string
		err = tx.QueryRowContext(ctx, "SELECT meter_id,unit FROM meters WHERE branch_id=$1 AND meter_id=$2 FOR UPDATE", branch, r.MeterID).Scan(&meter, &unit)
		if errors.Is(err, sql.ErrNoRows) {
			return result, ErrInvalid
		}
		if err != nil {
			return result, err
		}
		if r.importUnit != "" && unit != r.importUnit {
			return result, ErrInvalid
		}
		var same bool
		err = tx.QueryRowContext(ctx, "SELECT value=$3::numeric FROM readings WHERE meter_id=$1 AND reading_date=$2", meter, r.Date, r.Value).Scan(&same)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			_, err = tx.ExecContext(ctx, "INSERT INTO readings VALUES ($1,$2,$3)", meter, r.Date, r.Value)
			result.Inserted++
		case err != nil:
			return result, err
		case same:
			result.Unchanged++
		case replace:
			_, err = tx.ExecContext(ctx, "UPDATE readings SET value=$3 WHERE meter_id=$1 AND reading_date=$2", meter, r.Date, r.Value)
			result.Updated++
		default:
			return result, ErrConflict
		}
		if err != nil {
			return result, err
		}
	}
	return result, tx.Commit()
}
