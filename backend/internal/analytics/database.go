package analytics

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"time"

	"github.com/shopspring/decimal"
	"postcode.energy/backend/internal/metering"
)

const minPeers = 3

type branchScopeKey struct{}

// WithBranches carries the caller's authorized scope through both the alerts
// endpoint and a work request's server-side recalculation. An absent scope
// permits own history only; it never grants access to network comparisons.
func WithBranches(ctx context.Context, ids []string) context.Context {
	return context.WithValue(ctx, branchScopeKey{}, append([]string(nil), ids...))
}

type MonthlyReader interface {
	History(context.Context, string, string, string, string) ([]metering.MonthlyUsage, error)
	Usage(context.Context, []string, string, string) ([]metering.MonthlyUsage, error)
}

type Database struct {
	DB    *sql.DB
	Usage MonthlyReader
}

// Compare reads the existing registry metadata and metering's stored results.
// It does not import archive reference totals or write analytics-specific copies.
func (s Database) Compare(ctx context.Context, current metering.Calculation) (Comparison, error) {
	first, err := time.Parse("2006-01", current.Period)
	if err != nil || current.BranchID == "" || current.ResourceID == "" {
		return Comparison{}, metering.ErrInvalid
	}
	var region, areaText, typeID, heating string
	err = s.DB.QueryRowContext(ctx, `SELECT b.region_id,b.area_m2::text,COALESCE(d.type_id,''),COALESCE(d.heating_type,'')
 FROM branches b LEFT JOIN branch_details d USING(branch_id) WHERE b.branch_id=$1`, current.BranchID).
		Scan(&region, &areaText, &typeID, &heating)
	if err != nil {
		return Comparison{}, err
	}
	area, err := decimal.NewFromString(areaText)
	if err != nil || !area.IsPositive() {
		return Comparison{}, fmt.Errorf("analytics: invalid area for %s", current.BranchID)
	}
	seasonal := current.ResourceID == "HEAT" || current.ResourceID == "GAS" || (current.ResourceID == "EL" && heating == "electric")
	lookback, minimum := 6, 3
	if seasonal {
		lookback, minimum = 24, 2
	}
	from, previous := first.AddDate(0, -lookback, 0).Format("2006-01"), first.AddDate(0, -1, 0).Format("2006-01")
	months, err := s.Usage.History(ctx, current.BranchID, current.ResourceID, from, previous)
	if err != nil {
		return Comparison{}, err
	}
	comparison := Comparison{MinHistory: minimum}
	eligible := make([]metering.MonthlyUsage, 0, len(months))
	for _, month := range months {
		if month.BranchID != current.BranchID || month.ResourceID != current.ResourceID || month.Period < from || month.Period > previous || !usable(month, current.Unit) {
			continue
		}
		if month.Period == previous {
			comparison.PreviousQuantity = month.Quantity
		}
		if seasonal && month.Period[5:] != current.Period[5:] {
			continue
		}
		eligible = append(eligible, month)
	}
	sort.Slice(eligible, func(i, j int) bool { return eligible[i].Period < eligible[j].Period })
	if len(eligible) > minimum {
		eligible = eligible[len(eligible)-minimum:]
	}
	for _, month := range eligible {
		comparison.History = append(comparison.History, *month.Quantity)
	}
	if len(comparison.History) < minimum {
		comparison.HistoryReason = fmt.Sprintf("Для собственной истории нужно %d полных сопоставимых месяца; доступно %d.", minimum, len(comparison.History))
		if seasonal {
			comparison.HistoryReason += " Для сезонного ресурса сравнивается тот же календарный месяц двух прошлых лет."
		}
	}
	if typeID == "" {
		comparison.PeerReason = "Групповое сравнение недоступно: не указан тип отделения."
		return comparison, nil
	}
	scope, _ := ctx.Value(branchScopeKey{}).([]string)
	if len(scope) == 0 {
		comparison.PeerReason = "Групповое сравнение недоступно: нет разрешённой группы отделений."
		return comparison, nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT b.branch_id,b.area_m2::text
 FROM branches b JOIN branch_details d USING(branch_id)
 WHERE b.region_id=$1 AND d.type_id=$2 AND b.branch_id=ANY($3) AND b.branch_id<>$4
 AND ($5='' OR d.heating_type=$5) ORDER BY b.branch_id`, region, typeID, scope, current.BranchID, seasonalHeating(seasonal, heating))
	if err != nil {
		return Comparison{}, err
	}
	areas := map[string]decimal.Decimal{}
	ids := []string{}
	for rows.Next() {
		var id, text string
		if err := rows.Scan(&id, &text); err != nil {
			rows.Close()
			return Comparison{}, err
		}
		peerArea, err := decimal.NewFromString(text)
		if err != nil || !peerArea.IsPositive() {
			continue
		}
		areas[id] = peerArea
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return Comparison{}, err
	}
	if len(ids) > 0 && comparison.PreviousQuantity != nil {
		prior, err := s.Usage.Usage(ctx, ids, current.ResourceID, previous)
		if err != nil {
			return Comparison{}, err
		}
		now, err := s.Usage.Usage(ctx, ids, current.ResourceID, current.Period)
		if err != nil {
			return Comparison{}, err
		}
		priorByID := map[string]metering.MonthlyUsage{}
		for _, month := range prior {
			if _, ok := areas[month.BranchID]; ok && month.Period == previous && month.ResourceID == current.ResourceID && usable(month, current.Unit) {
				priorByID[month.BranchID] = month
			}
		}
		for _, month := range now {
			peerArea, ok := areas[month.BranchID]
			before, wasUsable := priorByID[month.BranchID]
			if !ok || !wasUsable || month.Period != current.Period || month.ResourceID != current.ResourceID || !usable(month, current.Unit) {
				continue
			}
			priorQuantity, _ := decimal.NewFromString(*before.Quantity)
			quantity, _ := decimal.NewFromString(*month.Quantity)
			comparison.PreviousPeers = append(comparison.PreviousPeers, priorQuantity.Mul(area).Div(peerArea).String())
			comparison.CurrentPeers = append(comparison.CurrentPeers, quantity.Mul(area).Div(peerArea).String())
		}
	}
	if len(comparison.CurrentPeers) < minPeers {
		comparison.PeerReason = fmt.Sprintf("Для группового сравнения нужны %d аналога того же региона и типа с полными данными за два месяца; доступно %d. Группа не расширялась.", minPeers, len(comparison.CurrentPeers))
		if comparison.PreviousQuantity == nil {
			comparison.PeerReason += " Нет полного расхода выбранного отделения за предыдущий месяц."
		}
	}
	return comparison, nil
}

func seasonalHeating(seasonal bool, heating string) string {
	if seasonal {
		return heating
	}
	return ""
}

func usable(month metering.MonthlyUsage, unit string) bool {
	if month.Quantity == nil || month.Coverage != "complete" || month.Unit != unit {
		return false
	}
	quantity, err := decimal.NewFromString(*month.Quantity)
	return err == nil && !quantity.IsNegative()
}
