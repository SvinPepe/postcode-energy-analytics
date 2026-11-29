package analytics

import (
	"context"
	_ "embed"
	"encoding/csv"
	"fmt"
	"io"
	"io/fs"
	"strconv"
	"strings"
	"time"

	"github.com/fastschema/fastschema/db"
	"github.com/shopspring/decimal"
)

//go:embed schema.sql
var Schema string

//go:embed demo.sql
var Demo string

// ImportArchive runs in the registry bootstrap transaction after branches.
// Existing values are preserved on restart, including explicit zero/null values.
func ImportArchive(ctx context.Context, tx db.Client, archive fs.FS) error {
	const base = "postcode_energy_synthetic/data/analytics/"
	if err := readContextCSV(archive, base+"monthly_attendance.csv", []string{"branch_id", "month", "open_days", "open_hours", "visitors", "context"}, func(row map[string]string) error {
		if row["branch_id"] == "" || !contextPeriod(row["month"]) {
			return fmt.Errorf("missing branch or invalid month")
		}
		days, err := contextInteger(row["open_days"], 31)
		if err != nil {
			return fmt.Errorf("open_days: %w", err)
		}
		hours, err := contextInteger(row["open_hours"], -1)
		if err != nil {
			return fmt.Errorf("open_hours: %w", err)
		}
		visitors, err := contextInteger(row["visitors"], -1)
		if err != nil {
			return fmt.Errorf("visitors: %w", err)
		}
		_, err = tx.Exec(ctx, `INSERT INTO monthly_attendance(branch_id,period,open_days,open_hours,visitors,context,source)
 VALUES($1,$2,$3,$4,$5,$6,'synthetic_archive') ON CONFLICT DO NOTHING`, row["branch_id"], row["month"], days, hours, visitors, row["context"])
		return err
	}); err != nil {
		return err
	}
	return readContextCSV(archive, base+"monthly_weather.csv", []string{"region_id", "month", "station_proxy", "normal_temperature_c", "mean_temperature_c", "hdd18", "cdd22"}, func(row map[string]string) error {
		if row["region_id"] == "" || row["station_proxy"] == "" || !contextPeriod(row["month"]) {
			return fmt.Errorf("missing region/station or invalid month")
		}
		values := make([]any, 0, 4)
		for _, field := range []string{"normal_temperature_c", "mean_temperature_c", "hdd18", "cdd22"} {
			var value any
			if row[field] != "" {
				number, err := decimal.NewFromString(row[field])
				if err != nil || ((field == "hdd18" || field == "cdd22") && number.IsNegative()) {
					return fmt.Errorf("invalid %s", field)
				}
				value = number.String()
			}
			values = append(values, value)
		}
		result, err := tx.Exec(ctx, `INSERT INTO monthly_weather(region_id,period,station_proxy,normal_temperature_c,mean_temperature_c,hdd18,cdd22,source)
 SELECT $1,$2,$3,$4,$5,$6,$7,'synthetic_archive' WHERE EXISTS(SELECT 1 FROM regions WHERE region_id=$1) ON CONFLICT DO NOTHING`,
			row["region_id"], row["month"], row["station_proxy"], values[0], values[1], values[2], values[3])
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count == 0 {
			regions, err := tx.Query(ctx, "SELECT region_id FROM regions WHERE region_id=$1", row["region_id"])
			if err != nil {
				return err
			}
			if len(regions) == 0 {
				return fmt.Errorf("unknown region %s", row["region_id"])
			}
		}
		return nil
	})
}

func contextPeriod(period string) bool {
	parsed, err := time.Parse("2006-01", period)
	return err == nil && parsed.Year() > 0
}

func contextInteger(raw string, maximum int64) (any, error) {
	if raw == "" {
		return nil, nil
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < 0 || (maximum >= 0 && value > maximum) {
		return nil, fmt.Errorf("expected a non-negative integer within range")
	}
	return value, nil
}

func readContextCSV(archive fs.FS, name string, required []string, visit func(map[string]string) error) error {
	file, err := archive.Open(name)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	defer file.Close()
	reader := csv.NewReader(file)
	header, err := reader.Read()
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	columns := map[string]int{}
	for i, field := range header {
		field = strings.TrimPrefix(field, "\ufeff")
		if _, exists := columns[field]; exists {
			return fmt.Errorf("%s: duplicate column %s", name, field)
		}
		columns[field] = i
	}
	for _, field := range required {
		if _, ok := columns[field]; !ok {
			return fmt.Errorf("%s: missing column %s", name, field)
		}
	}
	for line := 2; ; line++ {
		values, err := reader.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s:%d: %w", name, line, err)
		}
		row := map[string]string{}
		for _, field := range required {
			row[field] = values[columns[field]]
		}
		if err := visit(row); err != nil {
			return fmt.Errorf("%s:%d: %w", name, line, err)
		}
	}
}
