package metering

import (
	"archive/zip"
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"os"
	"strings"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// A single reserved pool connection keeps all temporary tables local to this test.
func TestTosnoReplay(t *testing.T) {
	archivePath := os.Getenv("REPLAY_ZIP")
	if archivePath == "" {
		t.Skip("run the metering-check Compose service for PostgreSQL replay")
	}
	archive, err := zip.OpenReader(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	fixture := func(name string) [][]string {
		t.Helper()
		f, err := archive.Open("postcode_energy_synthetic/data_replay/" + name)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		rows, err := csv.NewReader(f).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		return rows[1:]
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
	exec("CREATE TEMP TABLE branches(branch_id text PRIMARY KEY,region_id text,consumer_category text NOT NULL DEFAULT 'demo',includes_vat boolean NOT NULL DEFAULT false,area_m2 numeric); SET search_path TO pg_temp")
	exec(strings.ReplaceAll(Schema, "CREATE TABLE IF NOT EXISTS", "CREATE TEMP TABLE"))
	const branch = "OPS-47-005"
	const meter = "OPS-47-005-EL"
	exec("INSERT INTO branches(branch_id,region_id,area_m2) VALUES ($1,'47',150)", branch)
	exec("INSERT INTO meters VALUES ($1,$2,'EL','kWh')", meter, branch)
	for _, r := range fixture("metering/readings.csv") {
		if r[2] == meter {
			exec("INSERT INTO readings VALUES($1,$2,$3)", meter, r[3], r[4])
		}
	}
	for _, r := range fixture("metering/tariffs.csv") {
		if r[1] == "47" && r[2] == "EL" {
			exec("INSERT INTO tariffs VALUES($1,$2,$3,$4,'demo',false,$5,$6,$7,$8)", r[0], r[1], r[2], r[3], r[4], r[5], r[6], r[7])
		}
	}
	s := Store{db}
	key := Key{branch, "EL", "2026-10"}
	calc := func() Calculation {
		t.Helper()
		c, err := s.Calculation(ctx, key)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if c := calc(); c.Quantity != nil || c.Coverage != "missing_reading" {
		t.Fatalf("initial replay: %+v", c)
	}
	f, err := archive.Open("postcode_energy_synthetic/data_replay/demo/import_readings_valid.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := ParseCSV(f, branch)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []ImportResult{{Inserted: 1}, {Unchanged: 1}} {
		got, err := s.Record(ctx, "", branch, rows, false)
		if err != nil || got != want {
			t.Fatalf("import: %+v, %v", got, err)
		}
		c := calc()
		if c.Quantity == nil || *c.Quantity != "1200" || c.Cost == nil || *c.Cost != "9600.00" {
			t.Fatalf("after import: %+v", c)
		}
	}
	// A correction below the previous cumulative value is refused; the import left one revision.
	if _, err := s.Record(ctx, "", branch, []Reading{{MeterID: meter, Date: "2026-10-31", Value: "36000"}}, true); !errors.Is(err, ErrOrder) {
		t.Fatalf("decreasing correction: %v", err)
	}
	var revisions int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM reading_revisions WHERE meter_id=$1 AND old_value IS NULL", meter).Scan(&revisions); err != nil || revisions != 1 {
		t.Fatalf("revisions after import = %d, %v", revisions, err)
	}
	// The import stored October with the same numbers and ID as the live calculation.
	stored, err := s.Usage(ctx, []string{branch}, "EL", "2026-10")
	if err != nil || len(stored) != 1 || *stored[0].Quantity != "1200" || *stored[0].Cost != "9600.00" ||
		stored[0].CalculationID != calc().ID || *stored[0].PerM2 != "8.0000" {
		t.Fatalf("stored October after import: %+v, %v", stored, err)
	}
	rebuild := func() {
		t.Helper()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := RefreshAll(ctx, tx); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	// A full rebuild stores every month of the replayed archive history.
	rebuild()
	var months int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM monthly_usage WHERE branch_id=$1 AND resource_id='EL' AND quantity IS NOT NULL", branch).Scan(&months); err != nil || months < 30 {
		t.Fatalf("complete stored EL months = %d, %v", months, err)
	}
	// A second meter must contribute exactly once at branch level.
	exec("INSERT INTO meters VALUES('second',$1,'EL','kWh')", branch)
	exec("INSERT INTO readings VALUES('second','2026-09-30',10),('second','2026-10-31',12)")
	c := calc()
	if len(c.Meters) != 2 || *c.Quantity != "1202" || *c.Cost != "9616.00" {
		t.Fatalf("multiple meters: %+v", c)
	}
	// Rows inserted behind the service's back appear after a full rebuild.
	rebuild()
	history, err := s.History(ctx, branch, "EL", "2026-09", "2026-10")
	if err != nil || len(history) != 2 || history[1].Period != "2026-10" || *history[1].Quantity != "1202" || *history[1].Cost != "9616.00" {
		t.Fatalf("history after RefreshAll: %+v, %v", history, err)
	}
}
