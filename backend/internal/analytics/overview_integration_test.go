package analytics

import (
	"context"
	"database/sql"
	"os"
	"slices"
	"strings"
	"testing"

	"postcode.energy/backend/internal/metering"
	"postcode.energy/backend/internal/registry"
)

type overviewDirectory struct{ branches []registry.Branch }

func (d overviewDirectory) Branches(_ context.Context, ids []string, _ registry.BranchFilter) ([]registry.Branch, error) {
	result := []registry.Branch{}
	for _, b := range d.branches {
		if slices.Contains(ids, b.ID) {
			result = append(result, b)
		}
	}
	return result, nil
}
func (overviewDirectory) Catalog(context.Context) (registry.Catalog, error) {
	return registry.Catalog{Resources: []registry.Resource{{ID: "water", Name: "Вода", Unit: "м³", UnitLabel: "м³", ReadingStep: "0.001"}, {ID: "EL", Name: "Электричество", Unit: "kWh", UnitLabel: "кВт·ч", ReadingStep: "0.1"}}}, nil
}

func TestOverviewLiveRanking(t *testing.T) {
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
	exec(strings.ReplaceAll(Schema, "CREATE TABLE IF NOT EXISTS", "CREATE TEMP TABLE"))
	directory := overviewDirectory{}
	for _, id := range []string{"b", "p1", "p2", "p3"} {
		exec("INSERT INTO branches(branch_id,region_id,area_m2) VALUES($1,'77',150)", id)
		exec("INSERT INTO branch_details VALUES($1,'urban','district_heat')", id)
		exec("INSERT INTO meters VALUES($1,$1,'water','м³')", id)
		directory.branches = append(directory.branches, registry.Branch{ID: id, Name: id, Region: "77", Area: "150", TypeID: "urban"})
	}
	exec("INSERT INTO tariffs VALUES('rate','77','water','м³','demo',false,'2026-01-01','2027-01-01',60.48,'synthetic')")
	exec(`INSERT INTO readings VALUES
 ('b','2026-06-30',1180),('b','2026-07-31',1199),('b','2026-08-31',1220),('b','2026-09-30',1240),('b','2026-10-31',1268),
 ('p1','2026-08-31',1000),('p1','2026-09-30',1018),('p1','2026-10-31',1040),
 ('p2','2026-08-31',1000),('p2','2026-09-30',1019),('p2','2026-10-31',1042),
 ('p3','2026-08-31',1000),('p3','2026-09-30',1018),('p3','2026-10-31',1042)`)
	exec("INSERT INTO monthly_attendance VALUES('b','2026-10',26,234,800,'demo','synthetic_demo')")
	exec("INSERT INTO monthly_weather VALUES('77','2026-10','Demo',6,5.6,384.4,0,'synthetic_demo'),('47','2026-10','Foreign',6,5.6,384.4,0,'synthetic_demo')")
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := metering.RefreshAll(ctx, tx); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	usage := metering.Store{DB: db}
	service := OverviewService{DB: db, Directory: directory, Usage: usage, Insights: Service{Usage: usage, Comparisons: Database{DB: db, Usage: usage}}}
	scope := []string{"b", "p1", "p2", "p3"}
	query := OverviewQuery{Period: "2026-10", Resources: []string{"water"}}
	read := func(scope []string, q OverviewQuery) Overview {
		t.Helper()
		got, err := service.Overview(ctx, scope, q)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := read(scope, query)
	if got.Summary.Ranked != 4 || *got.Summary.Priority != "302.40" || got.Rows[0].ID != "b" || *got.Rows[0].Rank != 1 || len(got.Weather) != 1 || got.Weather[0].RegionID != "77" {
		t.Fatalf("ranking/scope: %+v", got)
	}
	water := got.Rows[0].Metrics[0]
	if *water.PerM2 != "0.186667" || *water.PerVisitor != "0.035" || *water.Priority != "302.40" {
		t.Fatalf("specific metrics: %+v", water)
	}
	query.Resources = []string{"water", "EL"}
	got = read(scope, query)
	if got.Summary.Ranked != 0 || got.Summary.Priority != nil || len(got.Rows) != 4 || got.Rows[0].Priority != nil {
		t.Fatalf("partial selection must not enter ranking: %+v", got)
	}
	query.Resources = []string{}
	got = read(scope, query)
	if got.Summary.Ranked != 0 || got.Rows[0].RankStatus != "no_selection" {
		t.Fatal("empty selection was ranked")
	}
	query.Resources = []string{"water"}
	exec("UPDATE monthly_attendance SET visitors=0 WHERE branch_id='b'")
	exec("UPDATE monthly_weather SET mean_temperature_c=-50 WHERE region_id='77'")
	got = read(scope, query)
	if got.Rows[0].Metrics[0].PerVisitor != nil || got.Rows[0].Metrics[0].PerVisitorStatus != "zero_visitors" || *got.Rows[0].Priority != "302.40" {
		t.Fatal("context changed detector/ranking")
	}
	exec("UPDATE monthly_attendance SET visitors=NULL WHERE branch_id='b'")
	got = read(scope, query)
	if got.Rows[0].Metrics[0].PerVisitorStatus != "missing_attendance" {
		t.Fatal("unknown visitors became zero")
	}
	got = read([]string{"b"}, query)
	if len(got.Rows) != 1 || *got.Rows[0].Priority != "483.84" {
		t.Fatal("employee overview leaked peer comparisons")
	}
	query.RegionID = "47"
	got = read([]string{"b"}, query)
	if len(got.Rows) != 0 || len(got.Weather) != 0 {
		t.Fatal("foreign region leaked context")
	}
	query.RegionID = ""
	query.Resources = []string{"UNKNOWN"}
	if _, err := service.Overview(ctx, scope, query); err != metering.ErrInvalid {
		t.Fatal("unknown resource accepted")
	}
	query.Resources = []string{"water", "water"}
	if _, err := service.Overview(ctx, scope, query); err != metering.ErrInvalid {
		t.Fatal("duplicate resource accepted")
	}
	// Preserve a real measured zero, but never expose it as perfect efficiency.
	exec("INSERT INTO meters VALUES('b-el','b','EL','kWh'); INSERT INTO readings VALUES('b-el','2026-09-30',1000),('b-el','2026-10-31',1000)")
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := metering.RefreshAll(ctx, tx); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	got = read([]string{"b"}, OverviewQuery{Period: "2026-10", Resources: []string{"EL"}})
	if len(got.Rows) != 1 {
		t.Fatalf("unexpected zero overview scope: %+v", got)
	}
	var electricityQuantity *string
	for _, metric := range got.Rows[0].Metrics {
		if metric.ResourceID == "EL" {
			electricityQuantity = metric.Quantity
		}
	}
	if got.Rows[0].EfficiencyIndex != nil || electricityQuantity == nil || *electricityQuantity != "0" {
		t.Fatalf("zero measurement was lost or ranked as efficient: %+v", got)
	}
}
