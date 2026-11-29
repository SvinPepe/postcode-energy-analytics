package analytics

import (
	"context"
	"testing"

	"postcode.energy/backend/internal/metering"
)

type stubUsage map[metering.Key]metering.Calculation

func (s stubUsage) Calculation(_ context.Context, k metering.Key) (metering.Calculation, error) {
	return s[k], nil
}

func ptr(s string) *string { return &s }

func TestLoadBenchmarks(t *testing.T) {
	single := `{"branch_id":"branch-b","resource_id":"water","period":"2026-10","previous_period":"2026-09","history":["19","21"],"previous_peers":["18","19","20"],"current_peers":["22","23","24"],"assumed_reducible_quantity":"5"}`
	list, err := LoadBenchmarks([]byte(single))
	if err != nil || len(list) != 1 || list[0].AssumedReducible != "5" {
		t.Fatalf("LoadBenchmarks single = %+v, %v", list, err)
	}
	arr, err := LoadBenchmarks([]byte("[" + single + "]"))
	if err != nil || len(arr) != 1 {
		t.Fatalf("LoadBenchmarks array = %+v, %v", arr, err)
	}
	if _, err := LoadBenchmarks([]byte(`{"branch_id":"branch-b","resource_id":"water","period":"2026-10","previous_period":"2026-09","history":["bad"]}`)); err == nil {
		t.Fatal("expected error for invalid benchmark number")
	}
}

func TestAlerts(t *testing.T) {
	ctx := context.Background()
	bench := Benchmarks{
		Key:              metering.Key{BranchID: "branch-b", ResourceID: "water", Period: "2026-10"},
		Previous:         "2026-09",
		History:          []string{"19", "21"},
		PreviousPeers:    []string{"18", "19", "20"},
		CurrentPeers:     []string{"22", "23", "24"},
		AssumedReducible: "5",
		Assumption:       "Проверка подтвердит устранимый расход 5 м³ ежемесячно при неизменном тарифе.",
	}
	octTariff := []metering.Tariff{{ID: "msk-water-oct", Rate: "60.48"}}
	sepCalc := metering.Calculation{
		Key:        metering.Key{BranchID: "branch-b", ResourceID: "water", Period: "2026-09"},
		ID:         "calc-sep",
		Unit:       "м³",
		Quantity:   ptr("20"),
		Cost:       ptr("1096.20"),
		Coverage:   "complete",
		CostStatus: "complete",
	}
	octKey := metering.Key{BranchID: "branch-b", ResourceID: "water", Period: "2026-10"}
	svc := Service{
		Usage: stubUsage{
			sepCalc.Key: sepCalc,
			octKey: {
				Key:        octKey,
				ID:         "calc-oct",
				Unit:       "м³",
				Quantity:   ptr("28"),
				Cost:       ptr("1693.44"),
				Coverage:   "complete",
				CostStatus: "complete",
				Meters:     []metering.Contribution{{MeterID: "water-b-01", Tariffs: octTariff}},
			},
			{BranchID: "branch-a", ResourceID: "water", Period: "2026-10"}: {
				Key:        metering.Key{BranchID: "branch-a", ResourceID: "water", Period: "2026-10"},
				ID:         "calc-a",
				Unit:       "м³",
				Quantity:   ptr("19"),
				Cost:       ptr("1149.12"),
				Coverage:   "complete",
				CostStatus: "complete",
			},
		},
		Benchmarks: []Benchmarks{bench},
	}

	// Golden scenario for branch-b.
	alerts, err := svc.Alerts(ctx, octKey)
	if err != nil || len(alerts) != 1 {
		t.Fatalf("golden Alerts = %+v, %v", alerts, err)
	}
	a := alerts[0]
	if a.Queue != "check_consumption" || *a.Priority != "302.40" || len(a.Signals) != 2 || a.Effect == nil || a.Effect.Amount != "302.40" {
		t.Fatalf("unexpected golden alert: %+v", a)
	}

	// A branch without comparison basis gets an explicit not-evaluated card, not "no excess".
	aKey := metering.Key{BranchID: "branch-a", ResourceID: "water", Period: "2026-10"}
	aAlerts, err := svc.Alerts(ctx, aKey)
	if err != nil || len(aAlerts) != 1 || aAlerts[0].Queue != "insufficient_data" || aAlerts[0].ID != AlertID(aKey) ||
		len(aAlerts[0].Signals) != 0 || aAlerts[0].Priority != nil || aAlerts[0].Effect != nil {
		t.Fatalf("branch-a Alerts = %+v, %v", aAlerts, err)
	}

	// A benchmark with too short a history and no peer group is not evaluated either.
	short := bench
	short.History, short.PreviousPeers, short.CurrentPeers = nil, nil, nil
	thin := svc
	thin.Benchmarks = []Benchmarks{short}
	if got, err := thin.Alerts(ctx, octKey); err != nil || len(got) != 1 || got[0].Queue != "insufficient_data" {
		t.Fatalf("thin benchmark Alerts = %+v, %v", got, err)
	}

	// Corrected quantity down to 20 clears consumption alert.
	svc.Usage.(stubUsage)[octKey] = metering.Calculation{
		Key:        octKey,
		ID:         "calc-oct-fixed",
		Unit:       "м³",
		Quantity:   ptr("20"),
		Cost:       ptr("1209.60"),
		Coverage:   "complete",
		CostStatus: "complete",
		Meters:     []metering.Contribution{{MeterID: "water-b-01", Tariffs: octTariff}},
	}
	cleared, err := svc.Alerts(ctx, octKey)
	if err != nil || len(cleared) != 0 {
		t.Fatalf("expected cleared alerts for 20 m3, got %+v, %v", cleared, err)
	}

	// Multiple tariffs within the month produce no_comparable_rate and nil priority.
	svc.Usage.(stubUsage)[octKey] = metering.Calculation{
		Key:        octKey,
		ID:         "calc-oct-split",
		Unit:       "м³",
		Quantity:   ptr("28"),
		Cost:       ptr("1750.00"),
		Coverage:   "complete",
		CostStatus: "complete",
		Meters:     []metering.Contribution{{MeterID: "water-b-01", Tariffs: []metering.Tariff{{Rate: "60.48"}, {Rate: "65.00"}}}},
	}
	split, err := svc.Alerts(ctx, octKey)
	if err != nil || len(split) != 1 || split[0].MoneyStatus != "no_comparable_rate" || split[0].Priority != nil || split[0].Effect != nil {
		t.Fatalf("unexpected split tariff alert: %+v, %v", split, err)
	}

	// Missing quantity produces clarify_data alert for any branch.
	missingKey := metering.Key{BranchID: "branch-a", ResourceID: "water", Period: "2026-11"}
	svc.Usage.(stubUsage)[missingKey] = metering.Calculation{
		Key:        missingKey,
		ID:         "calc-missing",
		Unit:       "м³",
		Quantity:   nil,
		Coverage:   "missing_reading",
		CostStatus: "incomplete_quantity",
	}
	clarify, err := svc.Alerts(ctx, missingKey)
	if err != nil || len(clarify) != 1 || clarify[0].Queue != "clarify_data" || clarify[0].Priority != nil {
		t.Fatalf("unexpected clarify alert: %+v, %v", clarify, err)
	}
}
