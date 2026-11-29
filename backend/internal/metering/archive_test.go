package metering

import (
	"archive/zip"
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

func TestArchiveMonthlyUsage(t *testing.T) {
	archivePath := os.Getenv("REPLAY_ZIP")
	if archivePath == "" {
		t.Skip("run the metering-check Compose service for PostgreSQL archive verification")
	}
	archive, err := zip.OpenReader(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	db, err := sql.Open("pgx", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `CREATE TEMP TABLE branches (
		branch_id text PRIMARY KEY, region_id text NOT NULL, area_m2 numeric,
		consumer_category text NOT NULL DEFAULT 'Прочие потребители', includes_vat boolean NOT NULL DEFAULT false
	); SET LOCAL search_path TO pg_temp`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, strings.ReplaceAll(Schema, "CREATE TABLE IF NOT EXISTS", "CREATE TEMP TABLE")); err != nil {
		t.Fatal(err)
	}
	const root = "postcode_energy_synthetic/data/"
	const branchColumns = "branch_id name region_id region locality type type_label address postal_code area_m2 floors staff_count timezone heating_type building_year employee_id manager_id photo_path photo_is_placeholder"
	if err := readArchiveCSV(archive, root+"registry/branches.csv", branchColumns, func(row []string) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO branches(branch_id,region_id,area_m2) VALUES ($1,$2,$3)", row[0], row[2], row[9])
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := ImportArchive(ctx, tx, archive); err != nil {
		t.Fatal(err)
	}
	if err := RefreshAll(ctx, tx); err != nil {
		t.Fatal(err)
	}
	const expectedColumns = "branch_id month resource_id unit consumption cost_rub tariff_id rate_rub meter_id reading_id previous_reading current_reading quality"
	count := 0
	months, branches, resources := map[string]bool{}, map[string]bool{}, map[string]bool{}
	err = readArchiveCSV(archive, root+"analytics/monthly_consumption.csv", expectedColumns, func(row []string) error {
		var unit, quantity, cost, coverage, costStatus string
		err := tx.QueryRowContext(ctx, `SELECT unit,quantity::text,cost_rub::text,coverage,cost_status
		  FROM monthly_usage WHERE branch_id=$1 AND period=$2 AND resource_id=$3`, row[0], row[1], resourceID(row[2])).
			Scan(&unit, &quantity, &cost, &coverage, &costStatus)
		if err != nil {
			return err
		}
		if unit != unitID(row[3]) || !sameDecimal(quantity, row[4]) || !sameDecimal(cost, row[5]) ||
			coverage != "complete" || costStatus != "complete" {
			t.Errorf("%s %s %s: got %s %s %s (%s/%s), want %s %s %s",
				row[0], row[1], row[2], unit, quantity, cost, coverage, costStatus, row[3], row[4], row[5])
		}
		count++
		months[row[1]], branches[row[0]], resources[row[2]] = true, true, true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count != 3536 || len(months) != 34 || len(branches) != 36 || len(resources) != 4 {
		t.Fatalf("archive coverage: rows=%d months=%d branches=%d resources=%d", count, len(months), len(branches), len(resources))
	}
	// A second bootstrap does not discard an operator's correction.
	if _, err := tx.ExecContext(ctx, "UPDATE readings SET value=38127.2 WHERE meter_id='OPS-47-005-EL' AND reading_date='2026-10-31'"); err != nil {
		t.Fatal(err)
	}
	if err := ImportArchive(ctx, tx, archive); err != nil {
		t.Fatal(err)
	}
	var corrected string
	if err := tx.QueryRowContext(ctx, "SELECT value::text FROM readings WHERE meter_id='OPS-47-005-EL' AND reading_date='2026-10-31'").Scan(&corrected); err != nil || corrected != "38127.2" {
		t.Fatalf("retained correction = %q, %v", corrected, err)
	}
}

func sameDecimal(left, right string) bool {
	a, errA := decimal.NewFromString(left)
	b, errB := decimal.NewFromString(right)
	return errA == nil && errB == nil && a.Equal(b)
}
