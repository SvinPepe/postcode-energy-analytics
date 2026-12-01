package analytics

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"postcode.energy/backend/internal/metering"
)

type RatingPrice struct {
	ResourceID string `json:"resource_id"`
	Unit       string `json:"unit"`
	Rate       string `json:"rate"`
}

type ResourceRatingReport struct {
	Period       string                  `json:"period"`
	BaselineYear int                     `json:"baseline_year"`
	Prices       []RatingPrice           `json:"reference_prices"`
	Objects      map[string]ObjectRating `json:"objects"`
}

type ObjectRating struct {
	Index         *string             `json:"index"`
	ActualValue   *string             `json:"actual_reference_value"`
	ExpectedValue *string             `json:"expected_reference_value"`
	Resources     []ResourceRatingRow `json:"resources"`
}

type ResourceRatingRow struct {
	ResourceID string  `json:"resource_id"`
	Status     string  `json:"status"`
	Unit       string  `json:"unit"`
	Quantity   *string `json:"quantity"`
	Expected   *string `json:"expected_quantity"`
	Index      *string `json:"index"`
}

func (s EfficiencyService) ResourceRating(ctx context.Context, scope []string, period string) (ResourceRatingReport, error) {
	month, err := time.Parse("2006-01", period)
	if err != nil || month.Year() < 2001 {
		return ResourceRatingReport{}, metering.ErrInvalid
	}
	report := ResourceRatingReport{
		Period: period, BaselineYear: min(historicalBaselineYear, month.Year()-1),
		Prices:  append([]RatingPrice{}, s.RatingPrices...),
		Objects: make(map[string]ObjectRating, len(scope)),
	}
	reader := efficiencyReadService{DB: s.DB, zeroConfirmed: s.ZeroConfirmed}
	readings, err := reader.readMetered(ctx, scope, "", period, report.BaselineYear)
	if err != nil {
		return ResourceRatingReport{}, err
	}
	resources := make(map[string][]ResourceRatingRow, len(scope))
	for key, reading := range readings {
		expected, ratingIndex := efficiencyValues(reading)
		resources[key.branch] = append(resources[key.branch], ResourceRatingRow{
			ResourceID: key.resource, Status: reading.Status, Unit: reading.Unit,
			Quantity: reading.Quantity, Expected: expected, Index: ratingIndex,
		})
	}
	prices := make(map[string]RatingPrice, len(report.Prices))
	for _, price := range report.Prices {
		prices[price.ResourceID] = price
	}
	for _, branch := range scope {
		report.Objects[branch] = resourceRating(resources[branch], prices)
	}
	return report, nil
}

func resourceRating(resources []ResourceRatingRow, prices map[string]RatingPrice) ObjectRating {
	result := ObjectRating{Resources: resources}
	if len(resources) == 0 {
		result.Resources = []ResourceRatingRow{}
		return result
	}
	slices.SortFunc(resources, func(a, b ResourceRatingRow) int { return strings.Compare(a.ResourceID, b.ResourceID) })
	complete := true
	actual, expected := decimal.Zero, decimal.Zero
	for i := range resources {
		entry := &resources[i]
		price, priced := prices[efficiencyResource(entry.ResourceID)]
		rate, rateErr := decimal.NewFromString(price.Rate)
		switch {
		case !priced || rateErr != nil || !rate.IsPositive():
			entry.Status = "no_reference_price"
		case entry.Index != nil && efficiencyUnit(entry.Unit) != efficiencyUnit(price.Unit):
			entry.Status = "incompatible_unit"
		}
		if entry.Status != "assessed" || entry.Quantity == nil || entry.Expected == nil {
			complete = false
			continue
		}
		quantity, qErr := decimal.NewFromString(*entry.Quantity)
		baseline, bErr := decimal.NewFromString(*entry.Expected)
		if qErr != nil || bErr != nil || quantity.IsNegative() || !baseline.IsPositive() {
			entry.Status = "incomplete_current_data"
			complete = false
			continue
		}
		actual = actual.Add(quantity.Mul(rate))
		expected = expected.Add(baseline.Mul(rate))
	}
	if complete && expected.IsPositive() {
		result.Index = stringPtr(index(actual, expected).StringFixed(2))
		result.ActualValue = stringPtr(actual.StringFixed(2))
		result.ExpectedValue = stringPtr(expected.StringFixed(2))
	}
	return result
}
