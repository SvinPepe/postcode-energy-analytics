package analytics

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"time"

	"github.com/shopspring/decimal"
	"postcode.energy/backend/internal/metering"
	"postcode.energy/backend/internal/registry"
)

type OverviewQuery struct {
	Period    string
	RegionID  string
	Resources []string // nil selects the whole catalog; an empty slice disables ranking.
}

type OverviewReader interface {
	Overview(context.Context, []string, OverviewQuery) (Overview, error)
}

type DirectoryReader interface {
	Branches(context.Context, []string, registry.BranchFilter) ([]registry.Branch, error)
	Catalog(context.Context) (registry.Catalog, error)
}

type UsageReader interface {
	Usage(context.Context, []string, string, string) ([]metering.MonthlyUsage, error)
}

type OverviewService struct {
	DB        *sql.DB
	Directory DirectoryReader
	Usage     UsageReader
	Insights  Reader
}

type Attendance struct {
	Visitors  *int64 `json:"visitors"`
	OpenDays  *int64 `json:"open_days"`
	OpenHours *int64 `json:"open_hours"`
	Context   string `json:"context"`
	Source    string `json:"source"`
}

type Weather struct {
	RegionID string  `json:"region_id"`
	Station  string  `json:"station_proxy"`
	Normal   *string `json:"normal_temperature_c"`
	Mean     *string `json:"mean_temperature_c"`
	Delta    *string `json:"temperature_delta_c"`
	HDD      *string `json:"hdd18"`
	CDD      *string `json:"cdd22"`
	Source   string  `json:"source"`
}

type ResourceMetric struct {
	ResourceID       string  `json:"resource_id"`
	Unit             string  `json:"unit"`
	Quantity         *string `json:"quantity"`
	PerM2            *string `json:"quantity_per_m2"`
	PerVisitor       *string `json:"quantity_per_visitor"`
	PerM2Status      string  `json:"per_m2_status"`
	PerVisitorStatus string  `json:"per_visitor_status"`
	Cost             *string `json:"cost_rub"`
	CostStatus       string  `json:"cost_status"`
	Priority         *string `json:"priority_rub"`
	Status           string  `json:"assessment_status"`
}

type OverviewRow struct {
	registry.Branch
	Attendance      *Attendance      `json:"attendance"`
	Metrics         []ResourceMetric `json:"metrics"`
	EfficiencyIndex *string          `json:"efficiency_index,omitempty"`
	Priority        *string          `json:"priority_rub"`
	Rank            *int             `json:"rank"`
	RankStatus      string           `json:"rank_status"`
	RankReasons     []string         `json:"rank_reasons"`
}

type OverviewSummary struct {
	Branches int     `json:"branches"`
	Ranked   int     `json:"ranked"`
	Unranked int     `json:"unranked"`
	Priority *string `json:"priority_rub"`
}

type Overview struct {
	Period    string              `json:"period"`
	RegionID  string              `json:"region_id"`
	Selected  []string            `json:"selected_resources"`
	Resources []registry.Resource `json:"resources"`
	Regions   []registry.Option   `json:"regions"`
	Weather   []Weather           `json:"weather"`
	Rows      []OverviewRow       `json:"rows"`
	Summary   OverviewSummary     `json:"summary"`
}

func overviewProfileKind(branch registry.Branch) string {
	switch branch.TypeID {
	case "urban", "district", "rural":
		return "ops"
	case "":
		if branch.ID == "branch-a" || branch.ID == "branch-b" {
			return "ops"
		}
		return ""
	default:
		return branch.TypeID
	}
}

func (s OverviewService) Overview(ctx context.Context, scope []string, query OverviewQuery) (Overview, error) {
	result := Overview{Period: query.Period, RegionID: query.RegionID, Selected: []string{}, Resources: []registry.Resource{}, Regions: []registry.Option{}, Weather: []Weather{}, Rows: []OverviewRow{}}
	month, err := time.Parse("2006-01", query.Period)
	if !contextPeriod(query.Period) || err != nil {
		return result, metering.ErrInvalid
	}
	branches, err := s.Directory.Branches(ctx, scope, registry.BranchFilter{})
	if err != nil {
		return result, err
	}
	catalog, err := s.Directory.Catalog(ctx)
	if err != nil {
		return result, err
	}
	result.Resources = catalog.Resources
	allowed := map[string]registry.Resource{}
	for _, resource := range catalog.Resources {
		allowed[resource.ID] = resource
	}
	if query.Resources == nil {
		for _, resource := range catalog.Resources {
			query.Resources = append(query.Resources, resource.ID)
		}
	}
	selected := map[string]bool{}
	for _, resource := range query.Resources {
		if _, ok := allowed[resource]; !ok || selected[resource] {
			return result, metering.ErrInvalid
		}
		selected[resource] = true
		result.Selected = append(result.Selected, resource)
	}
	regions := map[string]string{}
	visible := []registry.Branch{}
	ids := []string{}
	for _, branch := range branches {
		name := branch.RegionName
		if name == "" {
			name = "Регион " + branch.Region
		}
		regions[branch.Region] = name
		if query.RegionID == "" || query.RegionID == branch.Region {
			visible = append(visible, branch)
			ids = append(ids, branch.ID)
		}
	}
	for id, name := range regions {
		result.Regions = append(result.Regions, registry.Option{ID: id, Name: name})
	}
	sort.Slice(result.Regions, func(i, j int) bool { return result.Regions[i].ID < result.Regions[j].ID })
	// An arbitrary region parameter must not expose weather for inaccessible regions.
	if query.RegionID != "" {
		if _, ok := regions[query.RegionID]; !ok {
			return result, nil
		}
	}
	if len(ids) == 0 {
		return result, nil
	}
	attendance, weather, meters, err := s.loadOverviewContext(ctx, ids, query.Period)
	if err != nil {
		return result, err
	}
	result.Weather = weather
	usages := map[metering.Key]metering.MonthlyUsage{}
	for _, resource := range catalog.Resources {
		values, err := s.Usage.Usage(ctx, ids, resource.ID, query.Period)
		if err != nil {
			return result, err
		}
		for _, value := range values {
			usages[value.Key] = value
		}
	}
	ctx = WithBranches(ctx, scope)
	for _, branch := range visible {
		row := OverviewRow{Branch: branch, Attendance: attendance[branch.ID], Metrics: []ResourceMetric{}, RankReasons: []string{}}
		for _, resource := range catalog.Resources {
			key := metering.Key{BranchID: branch.ID, ResourceID: resource.ID, Period: query.Period}
			value, exists := usages[key]
			metric := ResourceMetric{ResourceID: resource.ID, Unit: resource.Unit, Status: "no_meter", CostStatus: "no_meter", PerM2Status: "missing_quantity", PerVisitorStatus: "missing_quantity"}
			if meters[branch.ID+"\x00"+resource.ID] {
				metric.Status, metric.CostStatus = "missing_usage", "incomplete_quantity"
				if exists {
					metric.Quantity, metric.Cost, metric.CostStatus, metric.Unit = value.Quantity, value.Cost, value.CostStatus, value.Unit
					metric.Status = "clarify_data"
					if value.Quantity != nil && value.Coverage == "complete" {
						if resource.ID == "EL" && value.Unit == "kWh" {
							if area, err := decimal.NewFromString(branch.Area); err == nil && area.IsPositive() {
								expected := area.Mul(ElectricityProfile(overviewProfileKind(branch), month.Month()))
								if actual, err := decimal.NewFromString(*value.Quantity); err == nil && actual.IsPositive() && expected.IsPositive() {
									eff := index(actual, expected).StringFixed(2)
									row.EfficiencyIndex = &eff
								}
							}
						}
						metric.PerM2, metric.PerM2Status = specific(value.Quantity, branch.Area, "missing_area")
						metric.PerVisitorStatus = "missing_attendance"
						if row.Attendance != nil && row.Attendance.Visitors != nil {
							metric.PerVisitor, metric.PerVisitorStatus = specific(value.Quantity, fmt.Sprint(*row.Attendance.Visitors), "zero_visitors")
						}
						cards, err := s.Insights.Alerts(ctx, key)
						if err != nil {
							return result, err
						}
						metric.Status, metric.Priority = "no_excess", stringPtr("0.00")
						for _, card := range cards {
							metric.Status, metric.Priority = card.Queue, card.Priority
							if card.CalculationID != value.CalculationID {
								metric.Status, metric.Priority = "refresh_required", nil
							}
						}
						if metric.Cost == nil || metric.CostStatus != "complete" {
							metric.Priority = nil
							if metric.Status == "no_excess" {
								metric.Status = "no_money"
							}
						}
					}
				}
			}
			row.Metrics = append(row.Metrics, metric)
		}
		rankRow(&row, selected, allowed)
		result.Rows = append(result.Rows, row)
	}
	sort.SliceStable(result.Rows, func(i, j int) bool {
		a, b := result.Rows[i], result.Rows[j]
		if (a.Priority != nil) != (b.Priority != nil) {
			return a.Priority != nil
		}
		if a.Priority != nil {
			x, _ := decimal.NewFromString(*a.Priority)
			y, _ := decimal.NewFromString(*b.Priority)
			if !x.Equal(y) {
				return x.GreaterThan(y)
			}
		}
		return a.ID < b.ID
	})
	total := decimal.Zero
	for i := range result.Rows {
		if result.Rows[i].Priority != nil {
			result.Summary.Ranked++
			rank := result.Summary.Ranked
			result.Rows[i].Rank = &rank
			amount, _ := decimal.NewFromString(*result.Rows[i].Priority)
			total = total.Add(amount)
		}
	}
	result.Summary.Branches = len(result.Rows)
	result.Summary.Unranked = len(result.Rows) - result.Summary.Ranked
	if result.Summary.Ranked > 0 {
		result.Summary.Priority = stringPtr(total.StringFixed(2))
	}
	return result, nil
}

func stringPtr(value string) *string { return &value }

func specific(quantity *string, denominator, missing string) (*string, string) {
	if quantity == nil {
		return nil, "missing_quantity"
	}
	base, err := decimal.NewFromString(denominator)
	if err != nil || !base.IsPositive() {
		return nil, missing
	}
	amount, err := decimal.NewFromString(*quantity)
	if err != nil || amount.IsNegative() {
		return nil, "missing_quantity"
	}
	return stringPtr(amount.DivRound(base, 6).String()), "complete"
}

func rankRow(row *OverviewRow, selected map[string]bool, resources map[string]registry.Resource) {
	row.RankStatus = "no_selection"
	if len(selected) == 0 {
		return
	}
	total := decimal.Zero
	for _, metric := range row.Metrics {
		if !selected[metric.ResourceID] {
			continue
		}
		if metric.Priority == nil {
			row.RankReasons = append(row.RankReasons, resources[metric.ResourceID].Name+": "+assessmentReason(metric.Status))
			continue
		}
		amount, err := decimal.NewFromString(*metric.Priority)
		if err != nil || amount.IsNegative() {
			row.RankReasons = append(row.RankReasons, resources[metric.ResourceID].Name+": нет денежной оценки")
			continue
		}
		total = total.Add(amount)
	}
	row.RankStatus = "incomplete"
	if len(row.RankReasons) == 0 {
		row.RankStatus = "ranked"
		row.Priority = stringPtr(total.StringFixed(2))
	}
}

func assessmentReason(status string) string {
	switch status {
	case "no_meter":
		return "нет прибора учёта"
	case "missing_usage", "clarify_data":
		return "нужны полные показания за месяц"
	case "insufficient_data":
		return "недостаточно данных для сравнения"
	case "refresh_required":
		return "данные изменились, обнови сводку"
	default:
		return "нет полной денежной оценки"
	}
}

func (s OverviewService) loadOverviewContext(ctx context.Context, ids []string, period string) (map[string]*Attendance, []Weather, map[string]bool, error) {
	attendance := map[string]*Attendance{}
	weather := []Weather{}
	meters := map[string]bool{}
	rows, err := s.DB.QueryContext(ctx, `SELECT branch_id,visitors,open_days,open_hours,context,source FROM monthly_attendance WHERE branch_id=ANY($1) AND period=$2`, ids, period)
	if err != nil {
		return nil, nil, nil, err
	}
	for rows.Next() {
		var id string
		var item Attendance
		if err := rows.Scan(&id, &item.Visitors, &item.OpenDays, &item.OpenHours, &item.Context, &item.Source); err != nil {
			rows.Close()
			return nil, nil, nil, err
		}
		attendance[id] = &item
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, nil, nil, err
	}
	rows, err = s.DB.QueryContext(ctx, `SELECT w.region_id,w.station_proxy,w.normal_temperature_c::text,w.mean_temperature_c::text,
 (w.mean_temperature_c-w.normal_temperature_c)::text,w.hdd18::text,w.cdd22::text,w.source
 FROM monthly_weather w WHERE w.period=$2 AND w.region_id IN(SELECT region_id FROM branches WHERE branch_id=ANY($1)) ORDER BY w.region_id`, ids, period)
	if err != nil {
		return nil, nil, nil, err
	}
	for rows.Next() {
		var item Weather
		if err := rows.Scan(&item.RegionID, &item.Station, &item.Normal, &item.Mean, &item.Delta, &item.HDD, &item.CDD, &item.Source); err != nil {
			rows.Close()
			return nil, nil, nil, err
		}
		weather = append(weather, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, nil, nil, err
	}
	rows, err = s.DB.QueryContext(ctx, `SELECT DISTINCT branch_id,resource_id FROM meters WHERE branch_id=ANY($1)`, ids)
	if err != nil {
		return nil, nil, nil, err
	}
	for rows.Next() {
		var branch, resource string
		if err := rows.Scan(&branch, &resource); err != nil {
			rows.Close()
			return nil, nil, nil, err
		}
		meters[branch+"\x00"+resource] = true
	}
	err = rows.Err()
	rows.Close()
	return attendance, weather, meters, err
}
