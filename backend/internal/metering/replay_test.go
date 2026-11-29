package metering

import (
	"archive/zip"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"os"
	"strconv"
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
	for _, name := range []string{"import_readings_ru_excel.csv", "import_readings_mixed.csv"} {
		file, err := archive.Open("postcode_energy_synthetic/data_replay/demo/" + name)
		if err != nil {
			t.Fatal(err)
		}
		report, err := s.ImportCSV(ctx, "", branch, file)
		file.Close()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if name == "import_readings_ru_excel.csv" {
			if report.Unchanged != 1 || report.Rejected != 0 {
				t.Fatalf("Excel import: %+v", report)
			}
			continue
		}
		expected, err := archive.Open("postcode_energy_synthetic/data_replay/demo/import_readings_mixed_expected.json")
		if err != nil {
			t.Fatal(err)
		}
		var fixture struct {
			ByLine map[string]string `json:"expected_by_line"`
		}
		err = json.NewDecoder(expected).Decode(&fixture)
		expected.Close()
		if err != nil {
			t.Fatal(err)
		}
		if report.Unchanged != 2 || report.Rejected != 7 || len(report.Rows) != len(fixture.ByLine) {
			t.Fatalf("mixed import totals: %+v", report)
		}
		for _, row := range report.Rows {
			want := fixture.ByLine[strconv.Itoa(row.Line)]
			if (want == "valid" && row.Status != "unchanged") || (want != "valid" && row.Code != want) {
				t.Errorf("mixed import row %d: %+v, want %q", row.Line, row, want)
			}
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
	exec("INSERT INTO branches(branch_id,region_id,area_m2) VALUES ('event-test','47',150)")
	exec("INSERT INTO meters VALUES ('event-meter','event-test','EL','kWh')")
	exec("INSERT INTO readings VALUES ('event-meter','2026-09-30',100),('event-meter','2026-10-31',25)")
	eventKey := Key{"event-test", "EL", "2026-10"}
	prior, err := s.Calculation(ctx, eventKey)
	if err != nil || prior.Coverage != "negative_delta" || prior.Quantity != nil {
		t.Fatalf("unconfirmed decrease = %+v, %v", prior, err)
	}
	event := CounterEvent{
		MeterID: "event-meter", Date: "2026-10-15", Kind: "replacement", PreviousFinal: "120", NewInitial: "5",
	}
	for _, want := range []ImportResult{{Inserted: 1}, {Unchanged: 1}} {
		got, err := s.RecordEvent(ctx, "", eventKey.BranchID, event)
		if err != nil || got != want {
			t.Fatalf("replacement = %+v, %v; want %+v", got, err, want)
		}
	}
	after, err := s.Calculation(ctx, eventKey)
	if err != nil || after.Quantity == nil || *after.Quantity != "40" || after.Cost == nil ||
		*after.Cost != "320.00" || len(after.Meters[0].Events) != 1 || after.Coverage != "complete" {
		t.Fatalf("confirmed replacement = %+v, %v", after, err)
	}
	if _, err := s.Record(ctx, "", eventKey.BranchID, []Reading{{MeterID: "event-meter", Date: "2026-10-14", Value: "115"}}, true); err != nil {
		t.Fatalf("reading before replacement: %v", err)
	}
	if _, err := s.Record(ctx, "", eventKey.BranchID, []Reading{{MeterID: "event-meter", Date: "2026-10-16", Value: "4"}}, true); !errors.Is(err, ErrOrder) {
		t.Fatalf("decrease after replacement: %v", err)
	}
	stored, err = s.Usage(ctx, []string{eventKey.BranchID}, "EL", "2026-10")
	if err != nil || len(stored) != 1 || stored[0].Quantity == nil || *stored[0].Quantity != "40" {
		t.Fatalf("stored total after replacement = %+v, %v", stored, err)
	}

	// The closing register belongs to October and the new register to November.
	event.Date, event.Kind, event.PreviousFinal, event.NewInitial = "2026-10-31", "reset", "25", "0"
	if _, err := s.RecordEvent(ctx, "", eventKey.BranchID, event); err != nil {
		t.Fatalf("confirmed reset at month end: %v", err)
	}
	if _, err := s.Record(ctx, "", eventKey.BranchID, []Reading{{MeterID: "event-meter", Date: "2026-11-30", Value: "9"}}, true); err != nil {
		t.Fatalf("reading after reset: %v", err)
	}
	october, err := s.Calculation(ctx, eventKey)
	if err != nil || october.Quantity == nil || *october.Quantity != "40" || len(october.Meters[0].Events) != 2 {
		t.Fatalf("October after reset = %+v, %v", october, err)
	}
	eventKey.Period = "2026-11"
	november, err := s.Calculation(ctx, eventKey)
	if err != nil || november.Quantity == nil || *november.Quantity != "9" || november.Cost == nil || *november.Cost != "72.00" {
		t.Fatalf("November after reset = %+v, %v", november, err)
	}

}
