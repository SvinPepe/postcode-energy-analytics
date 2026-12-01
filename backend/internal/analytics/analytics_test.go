package analytics

import (
	"context"
	"strings"
	"testing"

	"postcode.energy/backend/internal/metering"
)

type stubUsage map[metering.Key]metering.Calculation

func (s stubUsage) Calculation(_ context.Context, k metering.Key) (metering.Calculation, error) {
	return s[k], nil
}

func TestSensitiveHistoryAndPeerFallback(t *testing.T) {
	key := metering.Key{BranchID: "b", ResourceID: "EL", Period: "2026-10"}
	usage := metering.Calculation{
		Key: key, Quantity: ptr("20.000000000001"), Unit: "kWh", Coverage: "complete", CostStatus: "missing_tariff",
	}
	svc := Service{
		Usage: stubUsage{key: usage},
		Comparisons: stubComparisons{key: {
			History: []string{"20", "20", "20"}, MinHistory: 3,
			PeerReason: "Недостаточно аналогов. Группа не расширялась.",
		}},
	}
	got, err := svc.Alerts(context.Background(), key)
	if err != nil || len(got) != 1 || len(got[0].Signals) != 1 || got[0].Signals[0].Excess != "0.000000000001" || got[0].Priority != nil || got[0].Effect != nil {
		t.Fatalf("sensitive volume comparison without cost: %+v, %v", got, err)
	}
	if !strings.Contains(got[0].Recommendation, "электрооборудования") || !strings.Contains(got[0].Recommendation, "Группа не расширялась") {
		t.Fatalf("resource recommendation and fallback explanation: %q", got[0].Recommendation)
	}
}

func TestSingleMonthPeerExcessDoesNotAlert(t *testing.T) {
	key := metering.Key{BranchID: "b", ResourceID: "water", Period: "2026-10"}
	svc := Service{
		Usage: stubUsage{key: {Key: key, Quantity: ptr("28"), Coverage: "complete"}},
		Comparisons: stubComparisons{key: {
			MinHistory: 3, PreviousQuantity: ptr("18"),
			PreviousPeers: []string{"18", "19", "20"}, CurrentPeers: []string{"22", "23", "24"},
		}},
	}
	got, err := svc.Alerts(context.Background(), key)
	if err != nil || len(got) != 0 {
		t.Fatalf("one month above peers is not a persistent signal: %+v, %v", got, err)
	}
}

func TestCommonRateAcrossAllMeters(t *testing.T) {
	for _, rates := range [][]string{{"10", "10"}, {"10", "20"}} {
		usage := metering.Calculation{Cost: ptr("100.00"), CostStatus: "complete"}
		for _, rate := range rates {
			usage.Meters = append(usage.Meters, metering.Contribution{Tariffs: []metering.Tariff{{Rate: rate}}})
		}
		got, err := commonRate(usage)
		if err != nil || (rates[0] == rates[1] && (got == nil || got.String() != "10")) || (rates[0] != rates[1] && got != nil) {
			t.Fatalf("common rate for %v = %v, %v", rates, got, err)
		}
	}
}

func ptr(s string) *string { return &s }

type stubComparisons map[metering.Key]Comparison

func (s stubComparisons) Compare(_ context.Context, current metering.Calculation) (Comparison, error) {
	return s[current.Key], nil
}

func TestAlerts(t *testing.T) {
	ctx := context.Background()
	bench := Comparison{
		MinHistory:       3,
		History:          []string{"19", "21", "20"},
		PreviousQuantity: ptr("20"),
		PreviousPeers:    []string{"18", "19", "20"},
		CurrentPeers:     []string{"22", "23", "24"},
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
		Comparisons: stubComparisons{octKey: bench},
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
	thin.Comparisons = stubComparisons{octKey: short}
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
	if err != nil || len(clarify) != 1 || clarify[0].Queue != "clarify_data" || clarify[0].ReasonCode != "missing_reading" || clarify[0].Priority != nil {
		t.Fatalf("unexpected clarify alert: %+v, %v", clarify, err)
	}
}

type stubContext map[metering.Key]BranchContext

func (s stubContext) BranchContext(_ context.Context, c metering.Calculation) (BranchContext, error) {
	return s[c.Key], nil
}

func TestSuspiciousZeroAndSeasonalGuard(t *testing.T) {
	ctx := context.Background()
	elKey := metering.Key{BranchID: "NET-16-KZN-OPS-02", ResourceID: "EL", Period: "2026-10"}
	summerHeatKey := metering.Key{BranchID: "NET-16-KZN-OPS-02", ResourceID: "HEAT", Period: "2026-07"}
	winterHeatKey := metering.Key{BranchID: "NET-16-KZN-OPS-02", ResourceID: "HEAT", Period: "2026-11"}

	usage := stubUsage{
		elKey:         {Key: elKey, ID: "calc-el-0", Unit: "kWh", Quantity: ptr("0"), Coverage: "complete", CostStatus: "complete"},
		summerHeatKey: {Key: summerHeatKey, ID: "calc-heat-jul-0", Unit: "Gcal", Quantity: ptr("0"), Coverage: "complete", CostStatus: "complete"},
		winterHeatKey: {Key: winterHeatKey, ID: "calc-heat-nov-0", Unit: "Gcal", Quantity: ptr("0"), Coverage: "complete", CostStatus: "complete"},
	}
	comps := stubComparisons{
		elKey:         {MinHistory: 3, History: []string{"1400", "1500", "1450"}, PreviousQuantity: ptr("1450")},
		summerHeatKey: {MinHistory: 2, History: []string{"0", "0"}, PreviousQuantity: ptr("0"), CurrentPeers: []string{"0", "0", "0"}},
		winterHeatKey: {MinHistory: 2, CurrentPeers: []string{"15", "16", "14"}, PreviousQuantity: ptr("8"), PreviousPeers: []string{"7", "8", "9"}},
	}

	svc := Service{Usage: usage, Comparisons: comps}
	got, err := svc.Alerts(ctx, elKey)
	if err != nil || len(got) != 1 || got[0].Queue != "clarify_data" || got[0].ReasonCode != "suspicious_zero" {
		t.Fatalf("expected suspicious_zero clarify_data for EL=0, got %+v, %v", got, err)
	}

	summer, err := svc.Alerts(ctx, summerHeatKey)
	if err != nil || len(summer) != 0 {
		t.Fatalf("summer HEAT=0 should be normal, got %+v, %v", summer, err)
	}

	winter, err := svc.Alerts(ctx, winterHeatKey)
	if err != nil || len(winter) != 1 || winter[0].Queue != "clarify_data" || winter[0].ReasonCode != "suspicious_zero" {
		t.Fatalf("winter HEAT=0 when peers heat should alert clarify_data, got %+v, %v", winter, err)
	}

	svc.Context = stubContext{
		elKey: {
			ZeroConfirmed: true,
			Notes:         []BranchContextNote{{Kind: "confirmed_zero", Period: "2026-10", Title: "Простой подтверждён", Detail: "Ремонт"}},
		},
	}
	confirmed, err := svc.Alerts(ctx, elKey)
	if err != nil || len(confirmed) != 0 {
		t.Fatalf("confirmed zero should clear clarify_data alert, got %+v, %v", confirmed, err)
	}
}
