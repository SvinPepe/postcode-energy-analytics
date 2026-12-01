package analytics

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestLegacyNetworkZeroKeepsMeasurementWithoutDilutingRating(t *testing.T) {
	makeFacility := func(quantity, cost, previous int64) networkFacility {
		return networkFacility{
			NetworkRow: NetworkRow{Kind: "ops"}, area: decimal.NewFromInt(100),
			quantity:    decimal.NewNullDecimal(decimal.NewFromInt(quantity)),
			cost:        decimal.NewNullDecimal(decimal.NewFromInt(cost)),
			electricity: decimal.NewNullDecimal(decimal.NewFromInt(quantity)),
			previous:    decimal.NewNullDecimal(decimal.NewFromInt(previous)),
		}
	}
	zero := makeFacility(0, 0, 800)
	var totals networkTotals
	totals.add(zero, time.October, time.September)
	got := totals.metrics()
	if got.Quantity == nil || *got.Quantity != "0" || got.Cost == nil || *got.Cost != "0.00" || got.Index != nil || got.Assessed != 0 || got.Comparable != 0 {
		t.Fatalf("zero lost its quantity or entered the rating: %+v", got)
	}
	totals.add(makeFacility(800, 10, 800), time.October, time.September)
	got = totals.metrics()
	if got.Objects != 2 || got.Measuring != 2 || got.Assessed != 1 || got.Index == nil || *got.Index != "100.00" || got.ExpectedKWh == nil || *got.ExpectedKWh != "800" || got.Comparable != 1 {
		t.Fatalf("zero diluted a measured object's rating: %+v", got)
	}
	var previousZero networkTotals
	previousZero.add(makeFacility(800, 10, 0), time.October, time.September)
	if got := previousZero.metrics(); got.Comparable != 0 || got.IndexChange != nil || got.Index == nil {
		t.Fatalf("previous zero became a comparable efficiency month: %+v", got)
	}
}
