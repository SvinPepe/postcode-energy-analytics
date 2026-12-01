package analytics

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"postcode.energy/backend/internal/metering"
)

func TestEfficiencyScopeCheckedBeforeAnyDatabaseRead(t *testing.T) {
	// A nil DB would panic if a forbidden request reached QueryContext.
	for _, scope := range [][]string{nil, {}, {"other"}} {
		_, err := (efficiencyReadService{}).read(context.Background(), scope, "branch", "EL", "2025-01", 2024)
		if !errors.Is(err, errEfficiencyScope) {
			t.Fatalf("scope %v: %v", scope, err)
		}
	}
}

func TestEfficiencyReadsLiveUsageAndRejectsStaleMeterCoverage(t *testing.T) {
	if os.Getenv("ANALYTICS_DB_TEST") != "1" {
		t.Skip("set ANALYTICS_DB_TEST=1 with PG* connection settings")
	}
	db, err := sql.Open("pgx", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE TEMP TABLE branches(branch_id text PRIMARY KEY,region_id text); SET search_path TO pg_temp")
	exec("CREATE TEMP TABLE branch_details(branch_id text PRIMARY KEY,heating_type text)")
	exec(strings.ReplaceAll(metering.Schema, "CREATE TABLE IF NOT EXISTS", "CREATE TEMP TABLE"))
	exec(strings.ReplaceAll(Schema, "CREATE TABLE IF NOT EXISTS", "CREATE TEMP TABLE"))
	exec("INSERT INTO branches VALUES('branch','77'),('foreign','47'); INSERT INTO branch_details VALUES('branch','electric'),('foreign','electric'); INSERT INTO meters VALUES('meter','branch','EL','kWh')")
	history := efficiencyHistory()
	current := efficiencyHistory()[0]
	current.Period, current.Quantity = "2025-01", efficiencyNumber(*current.Quantity*2)
	reading := float64(100)
	exec("INSERT INTO readings VALUES('meter','2023-12-31',$1)", reading)
	for _, row := range append(history, current) {
		month, _ := time.Parse("2006-01", row.Period)
		reading += *row.Quantity
		exec("INSERT INTO readings VALUES('meter',$1,$2)", month.AddDate(0, 1, -1).Format(time.DateOnly), reading)
		exec(`INSERT INTO monthly_usage(branch_id,resource_id,period,unit,quantity,coverage,cost_status,calculation_id)
 VALUES('branch','EL',$1,'kWh',$2,'complete','no_comparable_rate',$3)`, row.Period, *row.Quantity, "test-"+row.Period)
		exec("INSERT INTO monthly_attendance VALUES('branch',$1,26,$2,$3,'','test')", row.Period, *row.Hours, *row.Visitors)
		exec("INSERT INTO monthly_weather VALUES('77',$1,'test',0,$2,$3,$4,'test')", row.Period, *row.Mean, *row.HDD, *row.CDD)
	}
	service := efficiencyReadService{DB: db}
	read := func() efficiencyReadResult {
		t.Helper()
		exec("SET default_transaction_read_only=on")
		result, err := service.read(ctx, []string{"branch"}, "branch", "EL", "2025-01", 2024)
		exec("SET default_transaction_read_only=off")
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	result := read()
	if result.Status != "assessed" || result.Estimate == nil || result.Estimate.Index == nil || *result.Estimate.Index != 200 {
		t.Fatalf("live initial usage: %+v", result)
	}
	exec("UPDATE monthly_usage SET quantity=quantity/2 WHERE branch_id='branch' AND period='2025-01'")
	if result := read(); result.Estimate == nil || result.Estimate.Index == nil || *result.Estimate.Index != 100 {
		t.Fatalf("current correction did not preserve frozen baseline: %+v", result)
	}
	exec("UPDATE monthly_usage SET quantity=9007199254740993.01 WHERE period='2025-01'")
	if result := read(); result.Quantity == nil || *result.Quantity != "9007199254740993.01" {
		t.Fatalf("authoritative quantity lost decimal digits: %+v", result)
	}
	exec("UPDATE monthly_usage SET quantity=$1 WHERE period='2025-01'", *current.Quantity/2)
	exec("UPDATE monthly_usage SET quantity=0 WHERE period='2025-01'")
	if result := read(); result.Status != "unconfirmed_zero" || result.Estimate != nil || result.Quantity == nil || *result.Quantity != "0" {
		t.Fatalf("measured zero was lost or became a perfect score: %+v", result)
	}
	service.zeroConfirmed = func(ctx context.Context, branch, resource, period, calculation string) (bool, error) {
		if branch != "branch" || resource != "EL" || period != "2025-01" {
			t.Fatal("confirmation lookup escaped requested scope")
		}
		// A real lookup may use the same one-connection DB pool. This query also
		// proves the input result set was closed before calling the adapter.
		var liveID string
		if err := db.QueryRowContext(ctx, "SELECT calculation_id FROM monthly_usage WHERE branch_id=$1 AND period=$2", branch, period).Scan(&liveID); err != nil {
			return false, err
		}
		return calculation == "test-2025-01" && calculation == liveID, nil
	}
	if result := read(); result.Status != "confirmed_zero" || result.Estimate != nil || result.CalculationID != "test-2025-01" {
		t.Fatalf("trusted zero confirmation was lost: %+v", result)
	}
	exec("UPDATE monthly_usage SET calculation_id='corrected-calculation' WHERE period='2025-01'")
	if result := read(); result.Status != "unconfirmed_zero" || result.Estimate != nil {
		t.Fatalf("stale confirmation was reused: %+v", result)
	}
	service.zeroConfirmed = nil
	exec("UPDATE monthly_usage SET quantity=$1 WHERE period='2025-01'", *current.Quantity/2)
	if _, err := service.read(ctx, []string{"branch"}, "foreign", "EL", "2025-01", 2024); !errors.Is(err, errEfficiencyScope) {
		t.Fatalf("foreign branch accepted: %v", err)
	}
	// Simulate adding a meter without rebuilding cached monthly_usage. Cached
	// coverage='complete' must not conceal its missing historical readings.
	exec("INSERT INTO meters VALUES('new-meter','branch','EL','kWh')")
	if result := read(); result.Status != "insufficient_baseline" || result.Estimate != nil {
		t.Fatalf("stale meter coverage accepted: %+v", result)
	}
	exec("DELETE FROM meters WHERE meter_id='new-meter'")
	exec("UPDATE monthly_usage SET coverage='missing_reading',quantity=NULL WHERE period='2025-01'")
	if result := read(); result.Status != "incomplete_current_data" || result.Estimate != nil || result.Quantity != nil {
		t.Fatalf("missing current quantity scored: %+v", result)
	}
	var count int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM monthly_usage").Scan(&count); err != nil || count != 13 {
		t.Fatalf("read service changed data: count=%d err=%v", count, err)
	}
}
