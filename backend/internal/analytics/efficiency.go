package analytics

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/shopspring/decimal"
	"postcode.energy/backend/internal/metering"
)

const historicalBaselineYear = 2024

type EfficiencyReader interface {
	Efficiency(context.Context, []string, metering.Key) (Efficiency, error)
	ElectricityDeviations(context.Context, []string, string) (map[string]ElectricityDeviation, error)
	ResourceRating(context.Context, []string, string) (ResourceRatingReport, error)
}

type EfficiencyService struct {
	DB            *sql.DB
	ZeroConfirmed func(context.Context, string, string, string, string) (bool, error)
	RatingPrices  []RatingPrice
}

type Efficiency struct {
	BranchID         string          `json:"branch_id"`
	ResourceID       string          `json:"resource_id"`
	Period           string          `json:"period"`
	Status           string          `json:"status"`
	Quantity         *string         `json:"quantity"`
	Unit             string          `json:"unit"`
	ExpectedQuantity *string         `json:"expected_quantity"`
	Index            *string         `json:"index"`
	BaselineYear     int             `json:"baseline_year"`
	Factors          []string        `json:"factors"`
	HeatingBalanceC  *float64        `json:"heating_balance_c"`
	ModeledOverrun   *ModeledOverrun `json:"modeled_overrun,omitempty"`
}

type ModeledOverrun struct {
	CalculationID string `json:"calculation_id"`
	Quantity      string `json:"excess_quantity"`
	AveragePrice  string `json:"average_price_rub_per_unit"`
	Cost          string `json:"excess_cost_rub"`
}

type ElectricityDeviation struct {
	Status      string  `json:"status"`
	ActualKWh   *string `json:"actual_kwh"`
	ExpectedKWh *string `json:"expected_kwh"`
	Index       *string `json:"index"`
	ExcessCost  *string `json:"excess_cost_rub"`
	ActualCost  *string `json:"actual_cost_rub,omitempty"`
}

func (s EfficiencyService) ElectricityDeviations(ctx context.Context, scope []string, period string) (map[string]ElectricityDeviation, error) {
	month, err := time.Parse("2006-01", period)
	if err != nil || month.Year() < 2001 {
		return nil, metering.ErrInvalid
	}
	reader := efficiencyReadService{DB: s.DB, zeroConfirmed: s.ZeroConfirmed}
	readings, err := reader.readMany(ctx, scope, "EL", period, min(historicalBaselineYear, month.Year()-1))
	if err != nil {
		return nil, err
	}
	deviations := make(map[string]ElectricityDeviation, len(readings))
	for branch, reading := range readings {
		entry := ElectricityDeviation{Status: reading.Status, ActualKWh: reading.Quantity}
		entry.ExpectedKWh, entry.Index = efficiencyValues(reading)
		if overrun := priceModeledOverrun(reading, entry.ExpectedKWh); overrun != nil {
			entry.ExcessCost, entry.ActualCost = &overrun.Cost, reading.Cost
		}
		deviations[branch] = entry
	}
	return deviations, nil
}

// Price the positive difference using this month's effective price. Dividing
// the complete billed total by volume allows the estimate to span tariff bands.
func priceModeledOverrun(reading efficiencyReadResult, expectedQuantity *string) *ModeledOverrun {
	if expectedQuantity == nil || reading.Quantity == nil || reading.Cost == nil {
		return nil
	}
	actual, actualErr := decimal.NewFromString(*reading.Quantity)
	expected, expectedErr := decimal.NewFromString(*expectedQuantity)
	cost, costErr := decimal.NewFromString(*reading.Cost)
	if actualErr != nil || expectedErr != nil || costErr != nil || !actual.IsPositive() || cost.IsNegative() {
		return nil
	}
	excess := decimal.Max(decimal.Zero, actual.Sub(expected))
	return &ModeledOverrun{
		CalculationID: reading.CalculationID,
		Quantity:      excess.String(),
		AveragePrice:  cost.Div(actual).String(),
		Cost:          excess.Mul(cost).DivRound(actual, 2).StringFixed(2),
	}
}

func efficiencyValues(reading efficiencyReadResult) (expected, index *string) {
	if reading.Estimate == nil || reading.Estimate.Index == nil {
		return nil, nil
	}
	return stringPtr(strconv.FormatFloat(reading.Estimate.Expected, 'f', -1, 64)),
		stringPtr(strconv.FormatFloat(*reading.Estimate.Index, 'f', 2, 64))
}

func (s EfficiencyService) Efficiency(ctx context.Context, scope []string, key metering.Key) (Efficiency, error) {
	resource := efficiencyResource(key.ResourceID)
	result := Efficiency{
		BranchID: key.BranchID, ResourceID: resource, Period: key.Period,
		BaselineYear: historicalBaselineYear, Factors: []string{},
	}
	month, err := time.Parse("2006-01", key.Period)
	if err != nil || month.Year() < 2001 {
		return result, metering.ErrInvalid
	}
	// An earlier read can still return the measured volume without training on
	// the requested month or borrowing data from a future baseline.
	baselineYear := min(historicalBaselineYear, month.Year()-1)
	reader := efficiencyReadService{DB: s.DB, zeroConfirmed: s.ZeroConfirmed}
	reading, err := reader.read(ctx, scope, key.BranchID, resource, key.Period, baselineYear)
	if errors.Is(err, errEfficiencyInput) {
		return result, metering.ErrInvalid
	}
	if err != nil {
		return result, err
	}
	result.Status, result.Quantity, result.Unit = reading.Status, reading.Quantity, reading.Unit
	result.ExpectedQuantity, result.Index = efficiencyValues(reading)
	if result.Index != nil {
		result.Factors, result.HeatingBalanceC = reading.Factors, reading.Estimate.Balance
		result.BaselineYear = baselineYear
	}
	if resource == "EL" {
		result.ModeledOverrun = priceModeledOverrun(reading, result.ExpectedQuantity)
	}
	return result, nil
}
