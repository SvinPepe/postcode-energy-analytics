package analytics

// Experimental #30 calculator. Deliberately not connected to HTTP, network,
// overview, or alerts until the method and missing-data policy are agreed.
// Floating point is used for statistical fitting, never monetary accounting.
import (
	"errors"
	"math"
	"math/bits"
	"slices"
	"strings"
	"time"
)

var errEfficiencyInput = errors.New("efficiency: incomplete or incompatible observations")

type efficiencyObservation struct {
	BranchID, ResourceID, Unit, Period, Coverage string
	Meters                                       []string
	Quantity, Hours, Visitors, HDD, CDD, Mean    *float64
	ZeroConfirmed                                bool // Set only from a trusted confirmation record (#32).
}

type efficiencySample struct {
	values         []float64
	quantity, days float64
	mean           float64
	hasMean        bool
}

type efficiencyQuality struct {
	BaselineWMAPE, LeaveOneOutWMAPE float64
	ZeroPredictions                 int
}

type efficiencyModel struct {
	branch, resource, unit, heating string
	year                            int
	meters                          []string
	names                           []string
	training                        []efficiencySample
	coefficients                    []float64
	balance                         *float64
	quality                         efficiencyQuality
}

type efficiencyEstimate struct {
	Status, WeatherBasis   string
	Expected               float64
	Index, DiagnosticIndex *float64
	Balance                *float64
	Quality                efficiencyQuality
	Extrapolated           []string
}

func efficiencyResource(id string) string {
	if id == "WATER" {
		return "water"
	}
	return id
}

func efficiencyUnit(unit string) string {
	if unit == "m3" || unit == "м3" || unit == "m³" {
		return "м³"
	}
	return unit
}

func efficiencyFeatures(resource, heating string) []string {
	switch resource {
	case "water":
		return []string{"days", "open_hours", "visitors"}
	case "HEAT", "GAS":
		return []string{"days", "hdd18"}
	case "EL":
		if heating != "electric" && heating != "district_heat" && heating != "gas" {
			return nil
		}
		names := []string{"days", "open_hours", "visitors", "cdd22"}
		if heating == "electric" {
			names = append(names, "hdd18")
		}
		return names
	}
	return nil
}

func finiteEfficiency(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }

func efficiencyMeterSet(meters []string) ([]string, error) {
	if len(meters) == 0 {
		return nil, errEfficiencyInput
	}
	copy := slices.Clone(meters)
	slices.Sort(copy)
	for i, meter := range copy {
		if meter == "" || (i > 0 && meter == copy[i-1]) {
			return nil, errEfficiencyInput
		}
	}
	return copy, nil
}

func efficiencyInput(row efficiencyObservation, names []string) (efficiencySample, time.Time, error) {
	period, err := time.Parse("2006-01", row.Period)
	if err != nil || row.Coverage != "complete" || row.Quantity == nil || !finiteEfficiency(*row.Quantity) || *row.Quantity < 0 {
		return efficiencySample{}, period, errEfficiencyInput
	}
	days := float64(period.AddDate(0, 1, -1).Day())
	result := efficiencySample{days: days, quantity: *row.Quantity}
	for _, name := range names {
		if name == "days" {
			result.values = append(result.values, days)
			continue
		}
		value := map[string]*float64{"open_hours": row.Hours, "visitors": row.Visitors, "hdd18": row.HDD, "cdd22": row.CDD}[name]
		if value == nil || !finiteEfficiency(*value) || *value < 0 {
			return efficiencySample{}, period, errEfficiencyInput
		}
		result.values = append(result.values, *value)
	}
	if row.Mean != nil {
		if !finiteEfficiency(*row.Mean) {
			return efficiencySample{}, period, errEfficiencyInput
		}
		result.mean, result.hasMean = *row.Mean, true
	}
	return result, period, nil
}

func fitEfficiencyModel(history []efficiencyObservation, heating string) (*efficiencyModel, error) {
	if len(history) != 12 {
		return nil, errEfficiencyInput
	}
	first := history[0]
	resource, unit := efficiencyResource(first.ResourceID), efficiencyUnit(first.Unit)
	expectedUnit := map[string]string{"EL": "kWh", "HEAT": "Gcal", "GAS": "м³", "water": "м³"}[resource]
	names := efficiencyFeatures(resource, heating)
	meters, err := efficiencyMeterSet(first.Meters)
	if err != nil || first.BranchID == "" || len(names) == 0 || unit != expectedUnit {
		return nil, errEfficiencyInput
	}
	m := &efficiencyModel{branch: first.BranchID, resource: resource, unit: unit, heating: heating, meters: meters, names: names}
	ordered := slices.Clone(history)
	slices.SortFunc(ordered, func(a, b efficiencyObservation) int { return strings.Compare(a.Period, b.Period) })
	for i, row := range ordered {
		sample, period, err := efficiencyInput(row, names)
		rowMeters, meterErr := efficiencyMeterSet(row.Meters)
		if err != nil || meterErr != nil || row.BranchID != m.branch || efficiencyResource(row.ResourceID) != resource || efficiencyUnit(row.Unit) != unit || !slices.Equal(rowMeters, meters) {
			return nil, errEfficiencyInput
		}
		if i == 0 {
			m.year = period.Year()
		}
		if period.Year() != m.year || int(period.Month()) != i+1 {
			return nil, errEfficiencyInput
		}
		m.training = append(m.training, sample)
	}
	m.coefficients = fitEfficiencyNNLS(m.training, -1)
	m.quality = efficiencyDiagnostics(m.training, m.coefficients)
	if !finiteEfficiency(m.quality.BaselineWMAPE) || !finiteEfficiency(m.quality.LeaveOneOutWMAPE) {
		return nil, errEfficiencyInput
	}
	heatIndex := slices.Index(names, "hdd18")
	if heatIndex < 0 || slices.ContainsFunc(m.training, func(r efficiencySample) bool { return !r.hasMean }) {
		return m, nil
	}
	for _, balance := range []float64{10, 12, 14, 16, 18} {
		transformed := efficiencyWeatherBasis(m.training, heatIndex, balance)
		if slices.ContainsFunc(transformed, func(row efficiencySample) bool {
			return slices.ContainsFunc(row.values, func(v float64) bool { return !finiteEfficiency(v) })
		}) {
			continue
		}
		coefficients := fitEfficiencyNNLS(transformed, -1)
		quality := efficiencyDiagnostics(transformed, coefficients)
		if !finiteEfficiency(quality.BaselineWMAPE) || !finiteEfficiency(quality.LeaveOneOutWMAPE) {
			continue
		}
		eligible, oldEligible := quality.ZeroPredictions == 0, m.quality.ZeroPredictions == 0
		if (eligible && !oldEligible) || (eligible == oldEligible && quality.LeaveOneOutWMAPE < m.quality.LeaveOneOutWMAPE) {
			selected := balance
			m.balance, m.coefficients, m.quality = &selected, coefficients, quality
		}
	}
	return m, nil
}

func efficiencyWeatherBasis(rows []efficiencySample, index int, balance float64) []efficiencySample {
	result := slices.Clone(rows)
	for i, row := range rows {
		result[i].values = slices.Clone(row.values)
		result[i].values[index] = math.Max(0, balance-row.mean) * row.days
	}
	return result
}

func efficiencyPredict(coefficients, values []float64) float64 {
	var result float64
	for i, value := range coefficients {
		result += value * values[i]
	}
	return result
}

func efficiencyDiagnostics(rows []efficiencySample, coefficients []float64) efficiencyQuality {
	var total, fittedError, looError float64
	quality := efficiencyQuality{}
	for i, row := range rows {
		predicted := efficiencyPredict(coefficients, row.values)
		total += row.quantity
		fittedError += math.Abs(predicted - row.quantity)
		looError += math.Abs(efficiencyPredict(fitEfficiencyNNLS(rows, i), row.values) - row.quantity)
		if row.quantity > 0 && predicted <= 1e-9 {
			quality.ZeroPredictions++
		}
	}
	if total > 0 {
		quality.BaselineWMAPE = math.Round(10000*fittedError/total) / 100
		quality.LeaveOneOutWMAPE = math.Round(10000*looError/total) / 100
	}
	return quality
}

func (m *efficiencyModel) estimate(row efficiencyObservation) (efficiencyEstimate, error) {
	result := efficiencyEstimate{Status: "assessed", WeatherBasis: "recorded_hdd18", Quality: m.quality, Extrapolated: []string{}}
	current, period, err := efficiencyInput(row, m.names)
	meters, meterErr := efficiencyMeterSet(row.Meters)
	if err != nil || meterErr != nil || row.BranchID != m.branch || efficiencyResource(row.ResourceID) != m.resource || efficiencyUnit(row.Unit) != m.unit || !slices.Equal(m.meters, meters) || period.Year() <= m.year {
		return result, errEfficiencyInput
	}
	for i, name := range m.names {
		if name == "days" {
			continue
		}
		low, high := math.Inf(1), math.Inf(-1)
		for _, sample := range m.training {
			value := sample.values[i] / sample.days
			low, high = math.Min(low, value), math.Max(high, value)
		}
		value := current.values[i] / current.days
		if value < low-1e-9 || value > high+1e-9 {
			result.Extrapolated = append(result.Extrapolated, name)
		}
	}
	if m.balance != nil {
		if !current.hasMean {
			return result, errEfficiencyInput
		}
		low, high := math.Inf(1), math.Inf(-1)
		for _, sample := range m.training {
			low, high = math.Min(low, sample.mean), math.Max(high, sample.mean)
		}
		if current.mean < low || current.mean > high {
			result.Extrapolated = append(result.Extrapolated, "mean_temperature_c")
		}
		balance := *m.balance
		result.Balance, result.WeatherBasis = &balance, "monthly_mean_change_point"
		current = efficiencyWeatherBasis([]efficiencySample{current}, slices.Index(m.names, "hdd18"), balance)[0]
	}
	result.Expected = efficiencyPredict(m.coefficients, current.values)
	if !finiteEfficiency(result.Expected) {
		return result, errEfficiencyInput
	}
	if result.Expected <= 1e-9 {
		result.Status, result.Expected = "zero_baseline", 0
		return result, nil
	}
	if current.quantity == 0 {
		result.Status = "unconfirmed_zero"
		if row.ZeroConfirmed {
			result.Status = "confirmed_zero"
		}
		return result, nil
	}
	calculated := math.Round(10000*current.quantity/result.Expected) / 100
	if !finiteEfficiency(calculated) {
		return result, errEfficiencyInput
	}
	if m.quality.ZeroPredictions > 0 {
		result.Status = "unstable_baseline"
	} else if len(result.Extrapolated) > 0 {
		result.Status = "extrapolated"
	}
	if result.Status == "assessed" {
		result.Index = &calculated
	} else {
		result.DiagnosticIndex = &calculated
	}
	return result, nil
}

func fitEfficiencyNNLS(rows []efficiencySample, skip int) []float64 {
	width := len(rows[0].values)
	best := make([]float64, width)
	var bestError float64
	for i, row := range rows {
		if i != skip {
			bestError += row.quantity * row.quantity / row.days
		}
	}
	for size := 1; size <= width; size++ {
		for mask := uint(1); mask < 1<<width; mask++ {
			if bits.OnesCount(mask) != size {
				continue
			}
			indices := []int{}
			for i := range width {
				if mask&(1<<i) != 0 {
					indices = append(indices, i)
				}
			}
			solution := efficiencyLeastSquares(rows, skip, indices)
			if solution == nil || slices.ContainsFunc(solution, func(v float64) bool { return v < -1e-9 || !finiteEfficiency(v) }) {
				continue
			}
			coefficients := make([]float64, width)
			for i, index := range indices {
				coefficients[index] = math.Max(0, solution[i])
			}
			var error float64
			for i, row := range rows {
				if i != skip {
					residual := row.quantity - efficiencyPredict(coefficients, row.values)
					error += residual * residual / row.days
				}
			}
			if error < bestError-1e-9 {
				best, bestError = coefficients, error
			}
		}
	}
	return best
}

func efficiencyLeastSquares(rows []efficiencySample, skip int, columns []int) []float64 {
	var q, r [][]float64
	var scales []float64
	for _, column := range columns {
		values := []float64{}
		var norm float64
		for i, row := range rows {
			if i != skip {
				value := row.values[column] / math.Sqrt(row.days)
				values = append(values, value)
				norm += value * value
			}
		}
		scale := math.Sqrt(norm)
		if scale <= 1e-12 {
			return nil
		}
		scales = append(scales, scale)
		for i := range values {
			values[i] /= scale
		}
		projections := []float64{}
		for _, basis := range q {
			var dot float64
			for i := range values {
				dot += basis[i] * values[i]
			}
			projections = append(projections, dot)
			for i := range values {
				values[i] -= dot * basis[i]
			}
		}
		var length float64
		for _, value := range values {
			length += value * value
		}
		length = math.Sqrt(length)
		if length < 1e-8 {
			return nil
		}
		r = append(r, append(projections, length))
		for i := range values {
			values[i] /= length
		}
		q = append(q, values)
	}
	result := make([]float64, len(columns))
	for i := len(columns) - 1; i >= 0; i-- {
		var rhs float64
		position := 0
		for k, row := range rows {
			if k != skip {
				rhs += q[i][position] * row.quantity / math.Sqrt(row.days)
				position++
			}
		}
		for j := i + 1; j < len(columns); j++ {
			rhs -= r[j][i] * result[j]
		}
		result[i] = rhs / r[i][i]
	}
	for i := range result {
		result[i] /= scales[i]
	}
	return result
}
