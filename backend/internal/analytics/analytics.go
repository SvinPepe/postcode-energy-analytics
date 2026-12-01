package analytics

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/shopspring/decimal"
	"postcode.energy/backend/internal/metering"
)

// Comparison contains comparable historical volumes and peer volumes scaled
// to the selected branch's area. It never contains the current actual in History.
type Comparison struct {
	History          []string
	MinHistory       int
	PreviousQuantity *string
	PreviousPeers    []string
	CurrentPeers     []string
	HistoryReason    string
	PeerReason       string
}

type BranchContextNote struct {
	Kind   string `json:"kind"`
	Period string `json:"period,omitempty"`
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
	Date   string `json:"date,omitempty"`
}

type BranchContext struct {
	ZeroConfirmed bool
	Notes         []BranchContextNote
}

type ContextReader interface {
	BranchContext(context.Context, metering.Calculation) (BranchContext, error)
}

type ComparisonReader interface {
	Compare(context.Context, metering.Calculation) (Comparison, error)
}
type Signal struct {
	Basis    string  `json:"basis"`
	Expected string  `json:"expected_quantity"`
	Excess   string  `json:"excess_quantity"`
	Cost     *string `json:"excess_cost_rub"`
}
type Effect struct {
	Amount     string `json:"rub_per_month"`
	Assumption string `json:"assumption"`
}
type Alert struct {
	metering.Key
	ID             string              `json:"alert_id"`
	CalculationID  string              `json:"calculation_id"`
	Quantity       *string             `json:"actual_quantity"`
	Unit           string              `json:"unit"`
	Signals        []Signal            `json:"signals"`
	Queue          string              `json:"queue"`
	ReasonCode     string              `json:"reason_code,omitempty"`
	Priority       *string             `json:"priority_rub"`
	MoneyStatus    string              `json:"money_status"`
	Recommendation string              `json:"recommendation"`
	Effect         *Effect             `json:"possible_effect"`
	ContextNotes   []BranchContextNote `json:"context_notes,omitempty"`
}
type Reader interface {
	Alerts(context.Context, metering.Key) ([]Alert, error)
}
type Service struct {
	Usage       metering.Reader
	Comparisons ComparisonReader
	Context     ContextReader
}

func median(values []string) (decimal.Decimal, error) {
	if len(values) == 0 {
		return decimal.Zero, errors.New("cannot compute median of empty slice")
	}
	numbers := make([]decimal.Decimal, len(values))
	for i, v := range values {
		num, err := decimal.NewFromString(v)
		if err != nil {
			return decimal.Zero, err
		}
		numbers[i] = num
	}
	sort.Slice(numbers, func(i, j int) bool { return numbers[i].LessThan(numbers[j]) })
	n := len(numbers)
	return numbers[(n-1)/2].Add(numbers[n/2]).Div(decimal.NewFromInt(2)), nil
}

// AlertID is the one card key per branch, resource and period that work requests refer to.
func AlertID(k metering.Key) string {
	return k.BranchID + "." + k.ResourceID + "." + k.Period
}

const insufficientData = "Недостаточно данных для сравнения: нет пригодной истории расхода и группы похожих отделений за период."

func (s Service) Alerts(ctx context.Context, k metering.Key) ([]Alert, error) {
	usage, err := s.Usage.Calculation(ctx, k)
	if err != nil {
		return nil, err
	}
	a := Alert{
		Key:           k,
		ID:            AlertID(k),
		CalculationID: usage.ID,
		Quantity:      usage.Quantity,
		Unit:          usage.Unit,
		Signals:       []Signal{},
		MoneyStatus:   usage.CostStatus,
	}
	if usage.Quantity == nil || usage.Coverage != "complete" {
		a.Queue = "clarify_data"
		a.ReasonCode = usage.Coverage
		if a.ReasonCode == "" || a.ReasonCode == "complete" {
			a.ReasonCode = "missing_reading"
		}
		a.Recommendation = "Сверить накопительные показания за период."
		if usage.Coverage == "negative_delta" {
			a.Recommendation = "Зафиксирована отрицательная разница показаний: проверьте замену/сброс счётчика или опечатку."
		}
		return []Alert{a}, nil
	}
	var branchCtx BranchContext
	if s.Context != nil {
		var ctxErr error
		branchCtx, ctxErr = s.Context.BranchContext(ctx, usage)
		if ctxErr != nil {
			return nil, ctxErr
		}
		if len(branchCtx.Notes) > 0 {
			a.ContextNotes = branchCtx.Notes
		}
	}
	bench, err := s.Comparisons.Compare(ctx, usage)
	if err != nil {
		return nil, err
	}
	limitations := strings.TrimSpace(strings.Join([]string{bench.HistoryReason, bench.PeerReason}, " "))
	actual, err := decimal.NewFromString(*usage.Quantity)
	if err != nil {
		return nil, err
	}
	if actual.IsZero() && !branchCtx.ZeroConfirmed && isSuspiciousZero(k, bench) {
		a.Queue = "clarify_data"
		a.ReasonCode = "suspicious_zero"
		a.Recommendation = "Зафиксирован нулевой расход при ненулевой истории или ожидаемом потреблении. Сверьте показание счётчика на объекте либо подтвердите простой отделения."
		if limitations != "" {
			a.Recommendation += " " + limitations
		}
		return []Alert{a}, nil
	}
	historyReady := len(bench.History) >= bench.MinHistory && bench.MinHistory > 0
	peersReady := bench.PreviousQuantity != nil && len(bench.PreviousPeers) >= minPeers && len(bench.CurrentPeers) >= minPeers
	if !historyReady && !peersReady {
		a.Queue = "insufficient_data"
		a.Recommendation = insufficientData
		if limitations != "" {
			a.Recommendation += " " + limitations
		}
		return []Alert{a}, nil
	}
	rate, err := commonRate(usage)
	if err != nil {
		return nil, err
	}
	if rate == nil && a.MoneyStatus == "complete" {
		a.MoneyStatus = "no_comparable_rate"
	}
	var minExcess *decimal.Decimal
	add := func(basis string, expected decimal.Decimal) error {
		excess := actual.Sub(expected)
		if !excess.IsPositive() {
			return nil
		}
		if minExcess == nil || excess.LessThan(*minExcess) {
			ex := excess
			minExcess = &ex
		}
		sig := Signal{Basis: basis, Expected: expected.String(), Excess: excess.String()}
		if rate != nil {
			cost := excess.Mul(*rate)
			amount := cost.StringFixed(2)
			sig.Cost = &amount
			if a.Priority == nil {
				a.Priority = &amount
			} else {
				currentPriority, err := decimal.NewFromString(*a.Priority)
				if err != nil {
					return err
				}
				if cost.LessThan(currentPriority) {
					a.Priority = &amount
				}
			}
		}
		a.Signals = append(a.Signals, sig)
		return nil
	}
	if historyReady {
		med, err := median(bench.History)
		if err != nil {
			return nil, err
		}
		if err := add("own_history", med); err != nil {
			return nil, err
		}
	}
	if peersReady {
		prevQty, err := decimal.NewFromString(*bench.PreviousQuantity)
		if err != nil {
			return nil, err
		}
		prevPeerMed, err := median(bench.PreviousPeers)
		if err != nil {
			return nil, err
		}
		if prevQty.GreaterThan(prevPeerMed) {
			currPeerMed, err := median(bench.CurrentPeers)
			if err != nil {
				return nil, err
			}
			if err := add("similar_branches", currPeerMed); err != nil {
				return nil, err
			}
		}
	}
	if len(a.Signals) == 0 {
		return []Alert{}, nil
	}
	a.Queue = "check_consumption"
	a.Recommendation = recommendation(k.ResourceID)
	if limitations != "" {
		a.Recommendation += " " + limitations
	}
	// Only a persistent peer signal supports an assumption about recurring use.
	// This is a conditional estimate, never a confirmed saving.
	for _, signal := range a.Signals {
		if signal.Basis == "similar_branches" && rate != nil && minExcess != nil {
			a.Effect = &Effect{
				Amount:     minExcess.Mul(*rate).StringFixed(2),
				Assumption: fmt.Sprintf("Оценка применима, только если проверка подтвердит повторяющийся устранимый расход %s %s в месяц при неизменном тарифе. До проверки экономия не подтверждена.", minExcess.String(), usage.Unit),
			}
		}
	}
	return []Alert{a}, nil
}

func recommendation(resource string) string {
	switch resource {
	case "water":
		return "Сверить показания и проверить возможный постоянный расход воды."
	case "EL":
		return "Сверить показания и проверить режим работы освещения и электрооборудования."
	case "HEAT":
		return "Сверить показания и проверить настройки отопления и теплопотери."
	case "GAS":
		return "Сверить показания и запросить проверку режима работы газового оборудования службой эксплуатации."
	default:
		return "Сверить показания и проверить режим потребления ресурса."
	}
}

func isOffSeasonHeating(k metering.Key) bool {
	if k.ResourceID != "HEAT" && k.ResourceID != "GAS" {
		return false
	}
	if len(k.Period) != 7 {
		return false
	}
	switch k.Period[5:] {
	case "05", "06", "07", "08", "09":
		return true
	default:
		return false
	}
}

func hasPositiveMedian(values []string) bool {
	if len(values) == 0 {
		return false
	}
	med, err := median(values)
	return err == nil && med.IsPositive()
}

func isSuspiciousZero(k metering.Key, bench Comparison) bool {
	if hasPositiveMedian(bench.History) || hasPositiveMedian(bench.CurrentPeers) {
		return true
	}
	if isOffSeasonHeating(k) {
		return false
	}
	if bench.PreviousQuantity != nil {
		prev, err := decimal.NewFromString(*bench.PreviousQuantity)
		if err == nil && prev.IsPositive() {
			return true
		}
	}
	return false
}

func commonRate(usage metering.Calculation) (*decimal.Decimal, error) {
	if usage.Cost == nil || usage.CostStatus != "complete" || len(usage.Meters) == 0 {
		return nil, nil
	}
	var common *decimal.Decimal
	for _, meter := range usage.Meters {
		if len(meter.Tariffs) != 1 {
			return nil, nil
		}
		rate, err := decimal.NewFromString(meter.Tariffs[0].Rate)
		if err != nil {
			return nil, err
		}
		if !rate.IsPositive() || (common != nil && !rate.Equal(*common)) {
			return nil, nil
		}
		common = &rate
	}
	return common, nil
}
