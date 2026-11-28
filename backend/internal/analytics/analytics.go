package analytics

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/shopspring/decimal"
	"postcode.energy/backend/internal/metering"
)

// Benchmarks are synthetic comparison volumes for peers of equal area.
type Benchmarks struct {
	metering.Key
	Previous         string   `json:"previous_period"`
	History          []string `json:"history"`
	PreviousPeers    []string `json:"previous_peers"`
	CurrentPeers     []string `json:"current_peers"`
	AssumedReducible string   `json:"assumed_reducible_quantity,omitempty"`
	Assumption       string   `json:"assumption,omitempty"`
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
	ID             string   `json:"alert_id"`
	CalculationID  string   `json:"calculation_id"`
	Quantity       *string  `json:"actual_quantity"`
	Unit           string   `json:"unit"`
	Signals        []Signal `json:"signals"`
	Queue          string   `json:"queue"`
	Priority       *string  `json:"priority_rub"`
	MoneyStatus    string   `json:"money_status"`
	Recommendation string   `json:"recommendation"`
	Effect         *Effect  `json:"possible_effect"`
}
type Reader interface {
	Alerts(context.Context, metering.Key) ([]Alert, error)
}
type Service struct {
	Usage      metering.Reader
	Demo       Benchmarks
	Benchmarks []Benchmarks
}

func LoadBenchmarks(data []byte) ([]Benchmarks, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, errors.New("empty benchmarks config")
	}
	var list []Benchmarks
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &list); err != nil {
			return nil, err
		}
	} else {
		var single Benchmarks
		if err := json.Unmarshal(trimmed, &single); err != nil {
			return nil, err
		}
		list = []Benchmarks{single}
	}
	for i, b := range list {
		if b.BranchID == "" || b.ResourceID == "" || b.Period == "" || b.Previous == "" {
			return nil, fmt.Errorf("benchmarks[%d]: missing required key fields", i)
		}
		for _, slice := range [][]string{b.History, b.PreviousPeers, b.CurrentPeers} {
			for _, v := range slice {
				if _, err := decimal.NewFromString(v); err != nil {
					return nil, fmt.Errorf("benchmarks[%d]: invalid number %q: %w", i, v, err)
				}
			}
		}
		if b.AssumedReducible != "" {
			val, err := decimal.NewFromString(b.AssumedReducible)
			if err != nil || !val.IsPositive() {
				return nil, fmt.Errorf("benchmarks[%d]: invalid assumed_reducible_quantity %q", i, b.AssumedReducible)
			}
		}
	}
	return list, nil
}

func (s Service) findBenchmark(k metering.Key) (Benchmarks, bool) {
	for _, b := range s.Benchmarks {
		if b.Key == k {
			return b, true
		}
	}
	if s.Demo.BranchID != "" && s.Demo.Key == k {
		return s.Demo, true
	}
	return Benchmarks{}, false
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
	if usage.Quantity == nil {
		a.Queue = "clarify_data"
		a.Recommendation = "Сверить накопительные показания за период."
		return []Alert{a}, nil
	}
	// An empty list means "compared, no excess"; a period without a usable basis says so.
	notEvaluated := func() ([]Alert, error) {
		a.Queue = "insufficient_data"
		a.Recommendation = insufficientData
		return []Alert{a}, nil
	}
	bench, ok := s.findBenchmark(k)
	if !ok {
		return notEvaluated()
	}
	previous := k
	previous.Period = bench.Previous
	prev, err := s.Usage.Calculation(ctx, previous)
	if err != nil {
		return nil, err
	}
	actual, err := decimal.NewFromString(*usage.Quantity)
	if err != nil {
		return nil, err
	}
	var rate *decimal.Decimal
	// Compare intervals only when all meters share a single common unit rate.
	if usage.Cost != nil && len(usage.Meters) > 0 && len(usage.Meters[0].Tariffs) == 1 {
		value, err := decimal.NewFromString(usage.Meters[0].Tariffs[0].Rate)
		if err != nil {
			return nil, err
		}
		rate = &value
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
	history := append([]string(nil), bench.History...)
	if prev.Quantity != nil {
		history = append(history, *prev.Quantity)
	}
	evaluated := len(history) >= 3 || (prev.Quantity != nil && len(bench.PreviousPeers) >= 3 && len(bench.CurrentPeers) >= 3)
	if !evaluated {
		return notEvaluated()
	}
	if len(history) >= 3 {
		med, err := median(history)
		if err != nil {
			return nil, err
		}
		if err := add("own_history", med); err != nil {
			return nil, err
		}
	}
	if prev.Quantity != nil && len(bench.PreviousPeers) >= 3 && len(bench.CurrentPeers) >= 3 {
		prevQty, err := decimal.NewFromString(*prev.Quantity)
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
	a.Recommendation = "Сверить показания и проверить возможный постоянный расход воды."
	if bench.AssumedReducible != "" && rate != nil && minExcess != nil {
		assumed, err := decimal.NewFromString(bench.AssumedReducible)
		if err != nil {
			return nil, err
		}
		if assumed.IsPositive() && minExcess.GreaterThanOrEqual(assumed) {
			assumption := bench.Assumption
			if assumption == "" {
				assumption = fmt.Sprintf("Проверка подтвердит устранимый расход %s %s ежемесячно при неизменном тарифе.", assumed.String(), usage.Unit)
			}
			a.Effect = &Effect{Amount: assumed.Mul(*rate).StringFixed(2), Assumption: assumption}
		}
	}
	return []Alert{a}, nil
}
