package metering

import "testing"

func TestMeterBoundaries(t *testing.T) {
	const start = "2026-09-30"
	const end = "2026-10-31"
	rates := []Tariff{{From: "2026-10-01", Until: "2026-10-16", Rate: "10"}, {From: "2026-10-16", Until: "2027-01-01", Rate: "20"}}
	read := func(date, value string) Reading { return Reading{MeterID: "meter", Date: date, Value: value} }
	cases := []struct {
		name                        string
		readings                    []Reading
		rates                       []Tariff
		qty, cost, coverage, status string
	}{
		{"crossing", []Reading{read(start, "10"), read(end, "18")}, rates, "8", "", "complete", "tariff_boundary"},
		{"boundary reading", []Reading{read(start, "10"), read("2026-10-15", "15"), read(end, "18")}, rates, "8", "110.00", "complete", "complete"},
		{"missing", []Reading{read(start, "10")}, rates, "", "", "missing_reading", "incomplete_quantity"},
		{"negative", []Reading{read(start, "10"), read(end, "3")}, rates, "", "", "negative_delta", "incomplete_quantity"},
		{"no rate", []Reading{read(start, "10"), read(end, "11")}, nil, "1", "", "complete", "missing_tariff"},
		{"zero", []Reading{read(start, "10"), read(end, "10")}, []Tariff{{From: "2026-01-01", Until: "2027-01-01", Rate: "8"}}, "0", "0.00", "complete", "complete"},
	}
	value := func(v *string) string {
		if v == nil {
			return ""
		}
		return *v
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, err := calculateMeter("meter", c.readings, c.rates, start, end)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if value(m.Quantity) != c.qty || value(m.Cost) != c.cost || m.Coverage != c.coverage || m.CostStatus != c.status {
				t.Fatalf("unexpected result: %+v", m)
			}
		})
	}
}

func TestAggregateMetersPriority(t *testing.T) {
	complete, err := aggregateMeters(Calculation{
		Meters: []Contribution{
			{Quantity: ptr("5"), Cost: ptr("50.00"), Coverage: "complete", CostStatus: "complete"},
			{Quantity: ptr("3"), Cost: ptr("30.00"), Coverage: "complete", CostStatus: "complete"},
		},
	})
	if err != nil || *complete.Quantity != "8" || *complete.Cost != "80.00" || complete.Coverage != "complete" || complete.CostStatus != "complete" {
		t.Fatalf("unexpected complete aggregation: %+v, err=%v", complete, err)
	}

	// Negative delta must dominate missing_reading regardless of meter order.
	negFirst, err := aggregateMeters(Calculation{
		Meters: []Contribution{
			{Coverage: "negative_delta", CostStatus: "incomplete_quantity"},
			{Coverage: "missing_reading", CostStatus: "incomplete_quantity"},
		},
	})
	if err != nil || negFirst.Coverage != "negative_delta" || negFirst.Quantity != nil {
		t.Fatalf("unexpected negative-first aggregation: %+v, err=%v", negFirst, err)
	}
	negSecond, err := aggregateMeters(Calculation{
		Meters: []Contribution{
			{Coverage: "missing_reading", CostStatus: "incomplete_quantity"},
			{Coverage: "negative_delta", CostStatus: "incomplete_quantity"},
		},
	})
	if err != nil || negSecond.Coverage != "negative_delta" || negSecond.Quantity != nil {
		t.Fatalf("unexpected negative-second aggregation: %+v, err=%v", negSecond, err)
	}

	// tariff_boundary must dominate missing_tariff regardless of meter order.
	boundaryAgg, err := aggregateMeters(Calculation{
		Meters: []Contribution{
			{Quantity: ptr("4"), Cost: nil, Coverage: "complete", CostStatus: "tariff_boundary"},
			{Quantity: ptr("2"), Cost: nil, Coverage: "complete", CostStatus: "missing_tariff"},
		},
	})
	if err != nil || *boundaryAgg.Quantity != "6" || boundaryAgg.Cost != nil || boundaryAgg.CostStatus != "tariff_boundary" {
		t.Fatalf("unexpected boundary aggregation: %+v, err=%v", boundaryAgg, err)
	}
}
