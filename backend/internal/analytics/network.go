package analytics

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"postcode.energy/backend/internal/metering"
	"postcode.energy/backend/internal/registry"
)

type NetworkQuery struct {
	Period, RegionID, CityID, Kind, ResourceID, Level string
}

type NetworkReader interface {
	Network(context.Context, []string, NetworkQuery) (NetworkReport, error)
}

type NetworkService struct{ DB *sql.DB }

type NetworkArea struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	RegionID  string   `json:"region_id"`
	CityID    string   `json:"city_id,omitempty"`
	Latitude  *float64 `json:"latitude,omitempty"`
	Longitude *float64 `json:"longitude,omitempty"`
}

type NetworkMetrics struct {
	Objects         int     `json:"object_count"`
	Assessed        int     `json:"assessed_count"`
	Measuring       int     `json:"quantity_count"`
	Priced          int     `json:"cost_count"`
	Anomalies       int     `json:"anomaly_count"`
	Comparable      int     `json:"comparable_count"`
	PricedAnomalies int     `json:"priced_anomaly_count"`
	Quantity        *string `json:"quantity"`
	Cost            *string `json:"cost_rub"`
	PerM2           *string `json:"quantity_per_m2"`
	Index           *string `json:"index"`
	ActualKWh       *string `json:"actual_kwh"`
	ExpectedKWh     *string `json:"expected_kwh"`
	ExcessCost      *string `json:"excess_cost_rub"`
	IndexChange     *string `json:"index_change"`
}

type NetworkRow struct {
	NetworkArea
	NetworkMetrics
	BranchID   string `json:"branch_id,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Address    string `json:"address,omitempty"`
	DataSource string `json:"data_source,omitempty"`
}

type NetworkReport struct {
	Period     string         `json:"period"`
	ResourceID string         `json:"resource_id"`
	Unit       string         `json:"unit"`
	Level      string         `json:"level"`
	Regions    []NetworkArea  `json:"regions"`
	Cities     []NetworkArea  `json:"cities"`
	Rows       []NetworkRow   `json:"rows"`
	Problems   []NetworkRow   `json:"problems"`
	Summary    NetworkMetrics `json:"summary"`
}

var electricityProfiles = map[string]int64{
	"ops": 8, "office": 10, "warehouse": 6, "sorting_center": 18, "logistics_center": 13,
}

// ElectricityProfile returns the version-one demo baseline in kWh/m² per month.
func ElectricityProfile(kind string, month time.Month) decimal.Decimal {
	rate := decimal.NewFromInt(electricityProfiles[kind])
	switch month {
	case time.December, time.January, time.February:
		return rate.Mul(decimal.New(115, -2))
	case time.June, time.July, time.August:
		return rate.Mul(decimal.New(108, -2))
	default:
		return rate
	}
}

type networkFacility struct {
	NetworkRow
	regionName, cityName         string
	cityLatitude, cityLongitude  *float64
	area                         decimal.Decimal
	quantity, cost               decimal.NullDecimal
	electricity, electricityCost decimal.NullDecimal
	previous                     decimal.NullDecimal
}

type networkTotals struct {
	NetworkMetrics
	quantity, area, cost, actual, expected, excessCost       decimal.Decimal
	pairedActual, pairedExpected, priorActual, priorExpected decimal.Decimal
}

func index(actual, expected decimal.Decimal) decimal.Decimal {
	return actual.Mul(decimal.NewFromInt(100)).DivRound(expected, 2)
}

func (t *networkTotals) add(f networkFacility, month, previousMonth time.Month) {
	t.Objects++
	if f.quantity.Valid {
		t.Measuring++
		t.quantity = t.quantity.Add(f.quantity.Decimal)
		t.area = t.area.Add(f.area)
	}
	if f.cost.Valid {
		t.Priced++
		t.cost = t.cost.Add(f.cost.Decimal)
	}
	expected := f.area.Mul(ElectricityProfile(f.Kind, month))
	// Zero remains a measured quantity above, but neither an unconfirmed zero
	// nor a confirmed shutdown is an efficiency score or a comparable month.
	if !expected.IsPositive() || !f.electricity.Valid || !f.electricity.Decimal.IsPositive() {
		return
	}
	actual := f.electricity.Decimal
	t.Assessed++
	t.actual = t.actual.Add(actual)
	t.expected = t.expected.Add(expected)
	if index(actual, expected).GreaterThan(decimal.NewFromInt(120)) {
		t.Anomalies++
		if f.electricityCost.Valid {
			t.PricedAnomalies++
			excess := actual.Sub(expected).Mul(f.electricityCost.Decimal).Div(actual)
			t.excessCost = t.excessCost.Add(excess)
		}
	}
	if f.previous.Valid && f.previous.Decimal.IsPositive() {
		t.Comparable++
		t.pairedActual = t.pairedActual.Add(actual)
		t.pairedExpected = t.pairedExpected.Add(expected)
		t.priorActual = t.priorActual.Add(f.previous.Decimal)
		t.priorExpected = t.priorExpected.Add(f.area.Mul(ElectricityProfile(f.Kind, previousMonth)))
	}
}

func (t networkTotals) metrics() NetworkMetrics {
	m := t.NetworkMetrics
	if m.Measuring > 0 {
		m.Quantity = stringPtr(t.quantity.String())
		m.PerM2 = stringPtr(t.quantity.DivRound(t.area, 6).String())
	}
	if m.Priced > 0 {
		m.Cost = stringPtr(t.cost.StringFixed(2))
	}
	if m.Assessed > 0 {
		m.ActualKWh = stringPtr(t.actual.String())
		m.ExpectedKWh = stringPtr(t.expected.String())
		m.Index = stringPtr(index(t.actual, t.expected).StringFixed(2))
	}
	if m.PricedAnomalies > 0 {
		m.ExcessCost = stringPtr(t.excessCost.StringFixed(2))
	}
	if m.Comparable > 0 {
		m.IndexChange = stringPtr(index(t.pairedActual, t.pairedExpected).Sub(index(t.priorActual, t.priorExpected)).StringFixed(2))
	}
	return m
}

func sortedNetworkAreas(areas map[string]NetworkArea) []NetworkArea {
	result := make([]NetworkArea, 0, len(areas))
	for _, area := range areas {
		result = append(result, area)
	}
	slices.SortFunc(result, func(a, b NetworkArea) int {
		if byName := strings.Compare(a.Name, b.Name); byName != 0 {
			return byName
		}
		return strings.Compare(a.ID, b.ID)
	})
	return result
}

func (s NetworkService) Network(ctx context.Context, scope []string, query NetworkQuery) (NetworkReport, error) {
	if query.Period == "" {
		query.Period = "2026-10"
	}
	if query.ResourceID == "" {
		query.ResourceID = "EL"
	}
	result := NetworkReport{Period: query.Period, ResourceID: query.ResourceID, Level: "region",
		Rows: []NetworkRow{}, Problems: []NetworkRow{}, Regions: []NetworkArea{}, Cities: []NetworkArea{}}
	month, err := time.Parse("2006-01", query.Period)
	if err != nil || (query.Kind != "" && electricityProfiles[query.Kind] == 0) ||
		(query.Level != "" && query.Level != "object") ||
		(query.RegionID != "" && !registry.ValidCode(query.RegionID)) || (query.CityID != "" && !registry.ValidCode(query.CityID)) {
		return result, metering.ErrInvalid
	}
	if query.RegionID != "" {
		result.Level = "city"
	}
	if query.CityID != "" || query.Level == "object" {
		result.Level = "object"
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT unit FROM resources WHERE resource_id=$1`, query.ResourceID).Scan(&result.Unit); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = metering.ErrInvalid
		}
		return result, err
	}
	if len(scope) == 0 {
		return result, nil
	}
	previous := month.AddDate(0, -1, 0)
	rows, err := s.DB.QueryContext(ctx, `SELECT b.branch_id,b.name,b.region_id,
 COALESCE(r.name, 'Регион ' || b.region_id),COALESCE(c.city_id, b.region_id || '-unassigned'),
 COALESCE(c.name,'Без населённого пункта'),c.latitude,c.longitude,b.latitude,b.longitude,COALESCE(d.address,''),b.data_source,b.area_m2::text,
 CASE WHEN d.type_id IN ('urban','district','rural') OR b.branch_id IN ('branch-a','branch-b') THEN 'ops' ELSE COALESCE(d.type_id,'') END,
 q.quantity::text,CASE WHEN q.cost_status='complete' THEN q.cost_rub::text END,
 e.quantity::text,CASE WHEN e.cost_status='complete' THEN e.cost_rub::text END,p.quantity::text
 FROM branches b
 LEFT JOIN regions r USING(region_id)
 LEFT JOIN localities c ON c.city_id=b.city_id AND c.region_id=b.region_id
 LEFT JOIN branch_details d USING(branch_id)
 LEFT JOIN monthly_usage q ON q.branch_id=b.branch_id AND q.period=$2 AND q.resource_id=$3 AND q.coverage='complete'
 LEFT JOIN monthly_usage e ON e.branch_id=b.branch_id AND e.period=$2 AND e.resource_id='EL' AND e.coverage='complete' AND e.unit='kWh'
 LEFT JOIN monthly_usage p ON p.branch_id=b.branch_id AND p.period=$4 AND p.resource_id='EL' AND p.coverage='complete' AND p.unit='kWh'
 WHERE b.branch_id=ANY($1) ORDER BY b.branch_id`, scope, query.Period, query.ResourceID, previous.Format("2006-01"))
	if err != nil {
		return result, err
	}
	defer rows.Close()
	regions, cities := map[string]NetworkArea{}, map[string]NetworkArea{}
	groups := map[string]*networkTotals{}
	entries := map[string]NetworkRow{}
	var total networkTotals
	for rows.Next() {
		var f networkFacility
		if err := rows.Scan(&f.BranchID, &f.Name, &f.RegionID, &f.regionName, &f.CityID, &f.cityName,
			&f.cityLatitude, &f.cityLongitude, &f.Latitude, &f.Longitude, &f.Address, &f.DataSource, &f.area, &f.Kind,
			&f.quantity, &f.cost, &f.electricity, &f.electricityCost, &f.previous); err != nil {
			return result, err
		}
		f.ID = f.BranchID
		region := NetworkArea{ID: f.RegionID, Name: f.regionName, RegionID: f.RegionID}
		city := NetworkArea{ID: f.CityID, Name: f.cityName, RegionID: f.RegionID, CityID: f.CityID,
			Latitude: f.cityLatitude, Longitude: f.cityLongitude}
		regions[region.ID] = region
		if query.RegionID != "" && query.RegionID != f.RegionID {
			continue
		}
		cities[city.ID] = city
		if (query.CityID != "" && query.CityID != f.CityID) || (query.Kind != "" && query.Kind != f.Kind) {
			continue
		}
		entry := NetworkRow{NetworkArea: region}
		if result.Level == "city" {
			entry.NetworkArea = city
		} else if result.Level == "object" {
			entry = f.NetworkRow
		}
		group := groups[entry.ID]
		if group == nil {
			group = &networkTotals{}
			groups[entry.ID], entries[entry.ID] = group, entry
		}
		group.add(f, month.Month(), previous.Month())
		total.add(f, month.Month(), previous.Month())
		var object networkTotals
		object.add(f, month.Month(), previous.Month())
		if object.Anomalies > 0 {
			f.NetworkMetrics = object.metrics()
			result.Problems = append(result.Problems, f.NetworkRow)
		}
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	for id, entry := range entries {
		entry.NetworkMetrics = groups[id].metrics()
		result.Rows = append(result.Rows, entry)
	}
	slices.SortFunc(result.Rows, func(a, b NetworkRow) int { return strings.Compare(a.ID, b.ID) })
	result.Regions, result.Cities = sortedNetworkAreas(regions), sortedNetworkAreas(cities)
	result.Summary = total.metrics()
	return result, nil
}
