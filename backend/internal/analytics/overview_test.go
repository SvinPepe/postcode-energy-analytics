package analytics

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/fastschema/fastschema/db"
	"postcode.energy/backend/internal/registry"
)

func TestSpecificMetrics(t *testing.T) {
	for _, test := range []struct {
		quantity                           *string
		denominator, missing, want, status string
	}{
		{ptr("28"), "150", "missing_area", "0.186667", "complete"},
		{ptr("28"), "800", "zero_visitors", "0.035", "complete"},
		{ptr("0"), "800", "zero_visitors", "0", "complete"},
		{ptr("28"), "0", "zero_visitors", "", "zero_visitors"},
		{ptr("28"), "", "missing_area", "", "missing_area"},
		{nil, "800", "zero_visitors", "", "missing_quantity"},
	} {
		got, status := specific(test.quantity, test.denominator, test.missing)
		if status != test.status || (test.want == "" && got != nil) || (test.want != "" && (got == nil || *got != test.want)) {
			t.Fatalf("specific metric: %v/%s = %v (%s)", test.quantity, test.denominator, got, status)
		}
	}
}

func TestRankingOnlyCompleteSelectedResources(t *testing.T) {
	resources := map[string]registry.Resource{"water": {ID: "water", Name: "Вода"}, "EL": {ID: "EL", Name: "Электричество"}}
	for _, test := range []struct {
		name     string
		selected map[string]bool
		metrics  []ResourceMetric
		want     *string
		status   string
	}{
		{"sum", map[string]bool{"water": true, "EL": true}, []ResourceMetric{{ResourceID: "water", Priority: ptr("302.40")}, {ResourceID: "EL", Priority: ptr("100.15")}}, ptr("402.55"), "ranked"},
		{"partial", map[string]bool{"water": true, "EL": true}, []ResourceMetric{{ResourceID: "water", Priority: ptr("302.40")}, {ResourceID: "EL", Status: "no_meter"}}, nil, "incomplete"},
		{"unselected missing", map[string]bool{"water": true}, []ResourceMetric{{ResourceID: "water", Priority: ptr("302.40")}, {ResourceID: "EL", Status: "no_meter"}}, ptr("302.40"), "ranked"},
		{"zero is known", map[string]bool{"water": true}, []ResourceMetric{{ResourceID: "water", Priority: ptr("0.00")}}, ptr("0.00"), "ranked"},
		{"insufficient", map[string]bool{"water": true}, []ResourceMetric{{ResourceID: "water", Status: "insufficient_data"}}, nil, "incomplete"},
		{"none", map[string]bool{}, []ResourceMetric{{ResourceID: "water", Priority: ptr("302.40")}}, nil, "no_selection"},
	} {
		t.Run(test.name, func(t *testing.T) {
			row := OverviewRow{Metrics: test.metrics, RankReasons: []string{}}
			rankRow(&row, test.selected, resources)
			if row.RankStatus != test.status || (test.want == nil && row.Priority != nil) || (test.want != nil && (row.Priority == nil || *row.Priority != *test.want)) {
				t.Fatalf("ranking: %+v", row)
			}
			if test.status == "incomplete" && len(row.RankReasons) == 0 {
				t.Fatal("missing reason for exclusion")
			}
		})
	}
}

type importClient struct {
	db.Client
	writes int
}

func (c *importClient) Exec(_ context.Context, _ string, _ ...any) (sql.Result, error) {
	c.writes++
	return driver.RowsAffected(1), nil
}

func TestContextImportValidation(t *testing.T) {
	const base = "postcode_energy_synthetic/data/analytics/"
	weather := "region_id,month,station_proxy,normal_temperature_c,mean_temperature_c,hdd18,cdd22\n47,2026-10,Станция,6,5.6,384.4,0\n"
	for _, test := range []struct {
		name, attendance string
		valid            bool
	}{
		{"zero and BOM", "\ufeffbranch_id,month,open_days,open_hours,visitors,context\nb,2026-10,0,0,0,Закрыто\n", true},
		{"null visitors", "branch_id,month,open_days,open_hours,visitors,context\nb,2026-10,26,234,,\n", true},
		{"negative visitors", "branch_id,month,open_days,open_hours,visitors,context\nb,2026-10,26,234,-1,\n", false},
		{"bad month", "branch_id,month,open_days,open_hours,visitors,context\nb,2026-13,26,234,800,\n", false},
		{"duplicate header", "branch_id,month,open_days,open_hours,visitors,visitors\n", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			archive := fstest.MapFS{base + "monthly_attendance.csv": {Data: []byte(test.attendance)}, base + "monthly_weather.csv": {Data: []byte(weather)}}
			client := &importClient{}
			err := ImportArchive(context.Background(), client, archive)
			if test.valid {
				if err != nil || client.writes != 2 {
					t.Fatalf("valid import: %v, writes %d", err, client.writes)
				}
			} else if err == nil || !strings.Contains(err.Error(), "monthly_attendance.csv") {
				t.Fatalf("invalid import lost diagnostic: %v", err)
			}
		})
	}
}
