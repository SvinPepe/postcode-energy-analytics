package analytics

import (
	"fmt"
	"sort"
	"strings"

	"github.com/shopspring/decimal"
	"postcode.energy/backend/internal/metering"
	"postcode.energy/backend/internal/registry"
)

// Report261Work represents an operations work order or planned maintenance task
// included in the 261-FZ measures sheet.
type Report261Work struct {
	ID               string
	BranchID         string
	Title            string
	WorkType         string
	Status           string
	DueDate          string
	CompletedOn      string
	Result           string
	ResourceID       string
	Period           string
	Priority         string
	EffectRub        string
	EffectAssumption string
	Recommendation   string
}

// ExportReport261 builds a 261-FZ compliance report (consumption, specific metrics,
// metering coverage per Art. 13, and measures per Art. 25) as XLSX or CSV.
func ExportReport261(overview Overview, electricity map[string]ElectricityDeviation, works []Report261Work, workTypes map[string]string, section, format string) ([]byte, string, error) {
	if section == "" {
		section = "all"
	}
	if section != "all" && section != "summary" && section != "consumption" && section != "works" {
		return nil, "", metering.ErrInvalid
	}
	if format != "xlsx" && format != "csv" {
		return nil, "", metering.ErrInvalid
	}

	branchMap := make(map[string]registry.Branch, len(overview.Rows))
	for _, row := range overview.Rows {
		branchMap[row.ID] = row.Branch
	}
	filteredWorks := make([]Report261Work, 0, len(works))
	for _, w := range works {
		if _, ok := branchMap[w.BranchID]; ok {
			filteredWorks = append(filteredWorks, w)
		}
	}
	sort.SliceStable(filteredWorks, func(i, j int) bool {
		if filteredWorks[i].BranchID != filteredWorks[j].BranchID {
			return filteredWorks[i].BranchID < filteredWorks[j].BranchID
		}
		return filteredWorks[i].ID < filteredWorks[j].ID
	})

	resourceNames := make(map[string]string, len(overview.Resources))
	for _, res := range overview.Resources {
		resourceNames[res.ID] = res.Name
	}

	summarySheet := build261SummarySheet(overview, electricity, filteredWorks)
	consumptionSheet := build261ConsumptionSheet(overview, electricity, resourceNames)
	worksSheet := build261WorksSheet(filteredWorks, branchMap, resourceNames, workTypes)

	if format == "csv" {
		switch section {
		case "summary":
			data, err := metering.ExportCSV(summarySheet.Rows)
			return data, metering.CSVMediaType, err
		case "works":
			data, err := metering.ExportCSV(worksSheet.Rows)
			return data, metering.CSVMediaType, err
		default:
			data, err := metering.ExportCSV(consumptionSheet.Rows)
			return data, metering.CSVMediaType, err
		}
	}

	var sheets []metering.ExportSheet
	switch section {
	case "summary":
		sheets = []metering.ExportSheet{summarySheet}
	case "consumption":
		sheets = []metering.ExportSheet{consumptionSheet}
	case "works":
		sheets = []metering.ExportSheet{worksSheet}
	default:
		sheets = []metering.ExportSheet{summarySheet, consumptionSheet, worksSheet}
	}
	data, err := metering.ExportXLSX(sheets...)
	return data, metering.ExcelMediaType, err
}

func build261SummarySheet(overview Overview, electricity map[string]ElectricityDeviation, works []Report261Work) metering.ExportSheet {
	regionLabel := "Все доступные регионы"
	if overview.RegionID != "" {
		regionLabel = "Регион " + overview.RegionID
		for _, opt := range overview.Regions {
			if opt.ID == overview.RegionID && opt.Name != "" {
				regionLabel = opt.Name
				break
			}
		}
	}

	assessedEL, anomalyEL := 0, 0
	for _, row := range overview.Rows {
		assessment := report261Electricity(row, electricity)
		if assessment.Index == nil {
			continue
		}
		assessedEL++
		if idxVal, err := decimal.NewFromString(*assessment.Index); err == nil && idxVal.GreaterThan(decimal.NewFromInt(120)) {
			anomalyEL++
		}
	}

	completedWorks, activeWorks, requestedWorks, verifications := 0, 0, 0, 0
	for _, w := range works {
		if w.WorkType == "verification" {
			verifications++
		}
		switch w.Status {
		case "completed":
			completedWorks++
		case "assigned", "in_progress":
			activeWorks++
		case "requested":
			requestedWorks++
		}
	}

	branchCount := fmt.Sprintf("%d", len(overview.Rows))
	assessedStr := fmt.Sprintf("%d (индекс > 120: %d)", assessedEL, anomalyEL)
	rankedStr := fmt.Sprintf("%d из %d", overview.Summary.Ranked, overview.Summary.Branches)
	worksStr := fmt.Sprintf("%d (выполнено: %d, в работе/назначено: %d, ожидает: %d, поверок ст. 13: %d)",
		len(works), completedWorks, activeWorks, requestedWorks, verifications)

	rows := [][]metering.ExportCell{
		metering.ExportText("Отчёт по энергосбережению и повышению энергетической эффективности (261-ФЗ, ст. 13, 25)"),
		metering.ExportText("Отчётный период", overview.Period),
		metering.ExportText("Регион выборки", regionLabel),
		metering.ExportText("Объектов в выборке", branchCount),
		metering.ExportText("Оценено по расходу относительно своей истории (EL)", assessedStr),
		metering.ExportText("Методика EL", "Факт к ожидаемому расходу по своей истории с учётом погоды и режима работы. Это не норматив энергоэффективности."),
		{metering.ExportText("Суммарный денежный приоритет проверок, руб.")[0], metering.ExportNumber(overview.Summary.Priority)},
		metering.ExportText("Ограничение денежной оценки", "Приоритет проверки не подтверждает причину перерасхода или достижимую экономию."),
		metering.ExportText("Объектов с полной денежной оценкой", rankedStr),
		metering.ExportText("Мероприятия и заявки (ст. 25)", worksStr),
		{},
		metering.ExportText(
			"Ресурс",
			"Единица",
			"Объектов с приборами (ст. 13)",
			"Объектов с полными замерами",
			"Объектов с перерасходом",
			"Суммарный расход",
			"Суммарная стоимость, руб.",
			"Оценка перерасхода, руб.",
		),
	}

	for _, res := range overview.Resources {
		var withMeter, withComplete, withExcess int
		qtySum, costSum, excessSum := decimal.Zero, decimal.Zero, decimal.Zero
		hasQty, hasCost, hasExcess := false, false, false

		for _, row := range overview.Rows {
			for _, m := range row.Metrics {
				if m.ResourceID != res.ID {
					continue
				}
				if m.Status != "no_meter" {
					withMeter++
				}
				if m.Quantity != nil {
					if q, err := decimal.NewFromString(*m.Quantity); err == nil {
						qtySum = qtySum.Add(q)
						hasQty = true
					}
					if m.Status != "no_meter" && m.Status != "missing_usage" && m.Status != "clarify_data" {
						withComplete++
					}
				}
				if m.Status == "check_consumption" {
					withExcess++
				}
				if m.Cost != nil && m.CostStatus == "complete" {
					if c, err := decimal.NewFromString(*m.Cost); err == nil {
						costSum = costSum.Add(c)
						hasCost = true
					}
				}
				if m.Priority != nil {
					if p, err := decimal.NewFromString(*m.Priority); err == nil {
						excessSum = excessSum.Add(p)
						hasExcess = true
					}
				}
			}
		}

		meterCount := fmt.Sprintf("%d", withMeter)
		completeCount := fmt.Sprintf("%d", withComplete)
		excessCount := fmt.Sprintf("%d", withExcess)
		row := metering.ExportText(res.Name, displayUnit(res.UnitLabel, res.Unit))
		row = append(row,
			metering.ExportNumber(&meterCount),
			metering.ExportNumber(&completeCount),
			metering.ExportNumber(&excessCount),
			optionalDecimalCell(hasQty, qtySum.String()),
			optionalDecimalCell(hasCost, costSum.StringFixed(2)),
			optionalDecimalCell(hasExcess, excessSum.StringFixed(2)),
		)
		rows = append(rows, row)
	}

	return metering.ExportSheet{Name: "Сводка 261-ФЗ", Rows: rows}
}

func build261ConsumptionSheet(overview Overview, electricity map[string]ElectricityDeviation, resourceNames map[string]string) metering.ExportSheet {
	rows := [][]metering.ExportCell{
		metering.ExportText(
			"Отчётный период",
			"Код объекта",
			"Наименование объекта",
			"Регион",
			"Тип объекта",
			"Адрес",
			"Площадь, м²",
			"Посетители",
			"Индекс расхода к своей истории (EL)",
			"Статус оценки EL",
			"Ресурс",
			"Единица",
			"Расход",
			"Расход на м²",
			"Расход на посетителя",
			"Стоимость, руб.",
			"Статус стоимости",
			"Денежный приоритет проверки, руб.",
			"Статус учёта и контроля (ст. 13)",
		),
	}

	for _, row := range overview.Rows {
		assessment := report261Electricity(row, electricity)
		regionName := row.RegionName
		if regionName == "" && row.Region != "" {
			regionName = "Регион " + row.Region
		}
		typeName := row.TypeName
		if typeName == "" {
			typeName = row.TypeID
		}
		var visitorsPtr *string
		if row.Attendance != nil && row.Attendance.Visitors != nil {
			v := fmt.Sprintf("%d", *row.Attendance.Visitors)
			visitorsPtr = &v
		}
		var areaPtr *string
		if row.Area != "" {
			area := row.Area
			areaPtr = &area
		}

		for _, m := range row.Metrics {
			resName := resourceNames[m.ResourceID]
			if resName == "" {
				resName = m.ResourceID
			}
			line := metering.ExportText(
				overview.Period,
				row.ID,
				row.Name,
				regionName,
				typeName,
				row.Address,
			)
			line = append(line,
				metering.ExportNumber(areaPtr),
				metering.ExportNumber(visitorsPtr),
				metering.ExportNumber(assessment.Index),
			)
			line = append(line, metering.ExportText(report261EfficiencyStatus(assessment.Status))...)
			line = append(line, metering.ExportText(resName, displayUnit("", m.Unit))...)
			line = append(line,
				metering.ExportNumber(m.Quantity),
				metering.ExportNumber(m.PerM2),
				metering.ExportNumber(m.PerVisitor),
				metering.ExportNumber(m.Cost),
			)
			line = append(line, metering.ExportText(costStatusLabel(m.CostStatus))...)
			line = append(line, metering.ExportNumber(m.Priority))
			line = append(line, metering.ExportText(assessmentStatusLabel(m.Status))...)
			rows = append(rows, line)
		}
	}

	return metering.ExportSheet{Name: "Потребление объектов", Rows: rows}
}

func build261WorksSheet(works []Report261Work, branches map[string]registry.Branch, resourceNames, workTypes map[string]string) metering.ExportSheet {
	rows := [][]metering.ExportCell{
		metering.ExportText(
			"Идентификатор работы",
			"Код объекта",
			"Наименование объекта",
			"Регион",
			"Вид мероприятия",
			"Наименование",
			"Статус",
			"Ресурс",
			"Период основания",
			"Срок",
			"Дата выполнения",
			"Условная оценка эффекта, руб./мес.",
			"Допущение оценки эффекта",
			"Итог / основание",
		),
	}

	for _, w := range works {
		branch := branches[w.BranchID]
		regionName := branch.RegionName
		if regionName == "" && branch.Region != "" {
			regionName = "Регион " + branch.Region
		}
		resName := resourceNames[w.ResourceID]
		if resName == "" {
			resName = w.ResourceID
		}
		var effectPtr *string
		if w.EffectRub != "" {
			v := w.EffectRub
			effectPtr = &v
		}
		summary := strings.TrimSpace(w.Result)
		if summary == "" {
			summary = strings.TrimSpace(w.Recommendation)
		}

		line := metering.ExportText(
			w.ID,
			w.BranchID,
			branch.Name,
			regionName,
			workTypeLabel(w.WorkType, workTypes),
			w.Title,
			workStatusLabel(w.Status),
			resName,
			w.Period,
			w.DueDate,
			w.CompletedOn,
		)
		line = append(line, metering.ExportNumber(effectPtr))
		line = append(line, metering.ExportText(w.EffectAssumption)...)
		line = append(line, metering.ExportText(summary)...)
		rows = append(rows, line)
	}

	return metering.ExportSheet{Name: "Мероприятия (ст. 25)", Rows: rows}
}

// Never substitute the legacy area/season index for the current assessment.
// Concurrent updates must not attach an index for another measured volume.
func report261Electricity(row OverviewRow, assessments map[string]ElectricityDeviation) ElectricityDeviation {
	entry, ok := assessments[row.ID]
	if !ok {
		return ElectricityDeviation{Status: "unavailable"}
	}
	for _, metric := range row.Metrics {
		if metric.ResourceID != "EL" {
			continue
		}
		if entry.Status == "assessed" || (entry.ActualKWh != nil && metric.Quantity != nil) {
			if entry.ActualKWh == nil || metric.Quantity == nil {
				return ElectricityDeviation{Status: "refresh_required"}
			}
			actual, aerr := decimal.NewFromString(*entry.ActualKWh)
			quantity, qerr := decimal.NewFromString(*metric.Quantity)
			if aerr != nil || qerr != nil || !actual.Equal(quantity) {
				return ElectricityDeviation{Status: "refresh_required"}
			}
		}
		if entry.Status != "assessed" {
			entry.Index = nil
		}
		return entry
	}
	return ElectricityDeviation{Status: "missing_usage"}
}

func report261EfficiencyStatus(status string) string {
	switch status {
	case "assessed":
		return "Оценено по своей истории"
	case "unconfirmed_zero":
		return "Нулевой расход требует сверки"
	case "confirmed_zero":
		return "Нулевой расход подтверждён"
	case "insufficient_baseline":
		return "Недостаточно базовой истории"
	case "incomplete_current_data":
		return "Неполные текущие данные"
	case "unstable_baseline":
		return "Неустойчивая базовая история"
	case "extrapolated":
		return "Условия вне диапазона базовой истории"
	case "missing_usage":
		return "Нет полных показаний"
	case "refresh_required":
		return "Данные изменились, повторите выгрузку"
	default:
		return "Оценка недоступна"
	}
}

func optionalDecimalCell(ok bool, text string) metering.ExportCell {
	if !ok {
		return metering.ExportCell{}
	}
	return metering.ExportCell{Text: text, Numeric: true}
}

func displayUnit(unitLabel, unit string) string {
	if unitLabel != "" {
		return unitLabel
	}
	switch unit {
	case "kWh", "kwh":
		return "кВт·ч"
	case "m3", "M3":
		return "м³"
	case "Gcal", "gcal":
		return "Гкал"
	default:
		return unit
	}
}

func costStatusLabel(status string) string {
	switch status {
	case "complete":
		return "Полная"
	case "tariff_boundary":
		return "Смена тарифа без замера"
	case "missing_tariff", "no_comparable_rate":
		return "Нет тарифа"
	case "no_meter":
		return "Нет прибора"
	case "incomplete_quantity":
		return "Неполные показания"
	default:
		return status
	}
}

func assessmentStatusLabel(status string) string {
	switch status {
	case "no_meter":
		return "Нет прибора учёта (ст. 13)"
	case "missing_usage":
		return "Нет показаний за период"
	case "clarify_data":
		return "Уточнить показания (ст. 13)"
	case "check_consumption":
		return "Требуется проверка перерасхода"
	case "no_excess":
		return "Приборный учёт, превышения нет"
	case "insufficient_data":
		return "Недостаточно данных для сравнения"
	case "no_money":
		return "Учёт полный, нет оценки в рублях"
	case "refresh_required":
		return "Требуется пересчёт"
	default:
		return status
	}
}

func workStatusLabel(status string) string {
	switch status {
	case "requested":
		return "Запрошена"
	case "assigned":
		return "Назначена"
	case "in_progress":
		return "В работе"
	case "completed":
		return "Выполнена"
	case "cancelled":
		return "Отменена"
	default:
		return status
	}
}

func workTypeLabel(workType string, workTypes map[string]string) string {
	if workType == "" {
		return "Проверка перерасхода"
	}
	if workTypes != nil {
		if label := strings.TrimSpace(workTypes[workType]); label != "" {
			return label
		}
	}
	switch workType {
	case "verification":
		return "Поверка прибора (ст. 13)"
	case "maintenance":
		return "ТО"
	case "repair":
		return "Ремонт"
	case "cleaning":
		return "Уборка"
	default:
		return workType
	}
}
