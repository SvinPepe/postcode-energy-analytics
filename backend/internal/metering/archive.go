package metering

import (
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"
)

const archiveMetering = "postcode_energy_synthetic/data/metering/"

func resourceID(id string) string {
	if id == "WATER" {
		return "water"
	}
	return id
}

func unitID(unit string) string {
	if unit == "m3" {
		return "м³"
	}
	return unit
}

// ImportArchive runs after the registry and resource catalog have been loaded.
// Existing readings and tariff edits take precedence over seed rows.
func ImportArchive(ctx context.Context, tx *sql.Tx, archive fs.FS) error {
	files := []struct {
		name, columns, query string
		args                 func([]string) ([]any, error)
	}{
		{"meters.csv", "meter_id branch_id equipment_id resource_id serial_no unit installed_on verification_due_on multiplier active",
			"INSERT INTO meters(meter_id,branch_id,resource_id,unit) VALUES ($1,$2,$3,$4) ON CONFLICT (meter_id) DO NOTHING",
			func(r []string) ([]any, error) {
				if r[8] != "1" || r[9] != "1" {
					return nil, errors.New("archive expects active meters with multiplier 1")
				}
				return []any{r[0], r[1], resourceID(r[3]), unitID(r[5])}, nil
			}},
		{"tariffs.csv", "tariff_id region_id resource_id unit valid_from valid_to_exclusive rate_rub source",
			`INSERT INTO tariffs(tariff_id,region_id,resource_id,unit,valid_from,valid_until,rate,source,consumer_category,includes_vat)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'Прочие потребители',false) ON CONFLICT (tariff_id) DO NOTHING`,
			func(r []string) ([]any, error) {
				return []any{r[0], r[1], resourceID(r[2]), unitID(r[3]), r[4], r[5], r[6], r[7]}, nil
			}},
		{"readings.csv", "reading_id branch_id meter_id reading_date reading_value unit source",
			`WITH matching_meter AS (
			     SELECT meter_id FROM meters WHERE meter_id=$1 AND branch_id=$4 AND unit=$5
			 ), inserted AS (
			     INSERT INTO readings(meter_id,reading_date,value)
			         SELECT meter_id,$2,$3 FROM matching_meter
			     ON CONFLICT (meter_id,reading_date) DO NOTHING
			 )
			 SELECT meter_id FROM matching_meter`,
			func(r []string) ([]any, error) {
				if !number.MatchString(r[4]) {
					return nil, ErrInvalid
				}
				return []any{r[2], r[3], r[4], r[1], unitID(r[5])}, nil
			}},
	}
	for _, f := range files {
		err := readArchiveCSV(archive, archiveMetering+f.name, f.columns, func(row []string) error {
			args, err := f.args(row)
			if err != nil {
				return err
			}
			if f.name == "readings.csv" {
				var meter string
				if err := tx.QueryRowContext(ctx, f.query, args...).Scan(&meter); errors.Is(err, sql.ErrNoRows) {
					return fmt.Errorf("meter %q does not match branch and unit", row[2])
				} else {
					return err
				}
			}
			_, err = tx.ExecContext(ctx, f.query, args...)
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func readArchiveCSV(archive fs.FS, path, columns string, read func([]string) error) error {
	file, err := archive.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	reader := csv.NewReader(file)
	header, err := reader.Read()
	if err != nil || !slices.Equal(header, strings.Fields(columns)) {
		return fmt.Errorf("%s: invalid CSV header", path)
	}
	for {
		row, err := reader.Read()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if err := read(row); err != nil {
			line, _ := reader.FieldPos(0)
			return fmt.Errorf("%s:%d: %w", path, line, err)
		}
	}
}
