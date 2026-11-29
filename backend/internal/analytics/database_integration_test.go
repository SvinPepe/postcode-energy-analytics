package analytics

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
	"postcode.energy/backend/internal/metering"
)

// All writes stay in connection-local temporary tables. Even when pointed at
// an existing PostgreSQL database, this test cannot alter application tables.
func TestDatabaseLiveCalculations(t *testing.T) {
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
	exec("CREATE TEMP TABLE branches(branch_id text PRIMARY KEY,region_id text,consumer_category text NOT NULL DEFAULT 'demo',includes_vat boolean NOT NULL DEFAULT false,area_m2 numeric); SET search_path TO pg_temp")
	exec("CREATE TEMP TABLE branch_details(branch_id text PRIMARY KEY,type_id text,heating_type text)")
	exec(strings.ReplaceAll(metering.Schema, "CREATE TABLE IF NOT EXISTS", "CREATE TEMP TABLE"))
	for _, branch := range []struct{ id, region, kind, area string }{
		{"b", "77", "urban", "150"}, {"p1", "77", "urban", "75"},
		{"p2", "77", "urban", "150"}, {"p3", "77", "urban", "300"},
		{"foreign", "47", "urban", "150"}, {"other-type", "77", "rural", "150"},
	} {
		exec("INSERT INTO branches(branch_id,region_id,area_m2) VALUES($1,$2,$3)", branch.id, branch.region, branch.area)
		exec("INSERT INTO branch_details VALUES($1,$2,'district_heat')", branch.id, branch.kind)
		exec("INSERT INTO meters VALUES($1,$2,'water','м³')", branch.id, branch.id)
	}
	exec("INSERT INTO tariffs VALUES('rate','77','water','м³','demo',false,'2026-01-01','2027-01-01',60.48,'synthetic')")
	for _, row := range []struct{ id, date, value string }{
		{"b", "2026-06-30", "1180"}, {"b", "2026-07-31", "1199"}, {"b", "2026-08-31", "1220"}, {"b", "2026-09-30", "1240"}, {"b", "2026-10-31", "1268"},
		{"p1", "2026-08-31", "1000"}, {"p1", "2026-09-30", "1009"}, {"p1", "2026-10-31", "1020"},
		{"p2", "2026-08-31", "1000"}, {"p2", "2026-09-30", "1019"}, {"p2", "2026-10-31", "1042"},
		{"p3", "2026-08-31", "1000"}, {"p3", "2026-09-30", "1036"}, {"p3", "2026-10-31", "1084"},
		{"foreign", "2026-08-31", "0"}, {"foreign", "2026-09-30", "1"}, {"foreign", "2026-10-31", "2"},
		{"other-type", "2026-08-31", "0"}, {"other-type", "2026-09-30", "1"}, {"other-type", "2026-10-31", "2"},
	} {
		exec("INSERT INTO readings VALUES($1,$2,$3)", row.id, row.date, row.value)
	}
	refresh := func() {
		t.Helper()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if err := metering.RefreshAll(ctx, tx); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	refresh()
	usage := metering.Store{DB: db}
	service := Service{Usage: usage, Comparisons: Database{DB: db, Usage: usage}}
	key := metering.Key{BranchID: "b", ResourceID: "water", Period: "2026-10"}
	manager := WithBranches(ctx, []string{"b", "p1", "p2", "p3", "foreign", "other-type"})
	read := func(ctx context.Context, expectedSignals int, history, priority string) Alert {
		t.Helper()
		got, err := service.Alerts(ctx, key)
		if err != nil || len(got) != 1 {
			t.Fatalf("alerts: %+v, %v", got, err)
		}
		if len(got[0].Signals) != expectedSignals || got[0].Signals[0].Expected != history || got[0].Priority == nil || *got[0].Priority != priority {
			t.Fatalf("unexpected live calculation: %+v", got[0])
		}
		return got[0]
	}
	gold := read(manager, 2, "20", "302.40")
	if gold.Signals[1].Expected != "23" || gold.Effect == nil || gold.Effect.Amount != "302.40" {
		t.Fatalf("golden peer comparison: %+v", gold)
	}
	read(WithBranches(ctx, []string{"b"}), 1, "20", "483.84")
	// Higher peer readings clear only the peer signal, not the own-history signal.
	exec("UPDATE readings SET value=CASE meter_id WHEN 'p1' THEN 1024 WHEN 'p2' THEN 1049 WHEN 'p3' THEN 1096 END WHERE meter_id IN ('p1','p2','p3') AND reading_date='2026-10-31'")
	refresh()
	read(manager, 1, "20", "483.84")
	// Changing an old reading updates the live historical median as well.
	exec("UPDATE readings SET value=1170 WHERE meter_id='b' AND reading_date='2026-06-30'")
	refresh()
	read(manager, 1, "21", "423.36")
}
