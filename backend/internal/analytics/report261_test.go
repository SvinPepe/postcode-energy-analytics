package analytics

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"io"
	"strings"
	"testing"

	"postcode.energy/backend/internal/metering"
	"postcode.energy/backend/internal/registry"
)

func strPtr(v string) *string { return &v }

func TestExportReport261XLSXAndCSV(t *testing.T) {
	visitors := int64(800)
	overview := Overview{
		Period:   "2026-10",
		RegionID: "77",
		Regions:  []registry.Option{{ID: "77", Name: "Москва"}},
		Resources: []registry.Resource{
			{ID: "water", Name: "Питьевая вода", Unit: "m3", UnitLabel: "м³"},
			{ID: "EL", Name: "Электроэнергия", Unit: "kWh", UnitLabel: "кВт·ч"},
		},
		Rows: []OverviewRow{
			{
				Branch: registry.Branch{
					ID:         "branch-b",
					Name:       "ОПС Б",
					Region:     "77",
					RegionName: "Москва",
					TypeID:     "urban",
					TypeName:   "Городское",
					Address:    "ул. Примерная, 2",
					Area:       "120",
				},
				Attendance:      &Attendance{Visitors: &visitors},
				EfficiencyIndex: strPtr("135.00"),
				Priority:        strPtr("302.40"),
				Metrics: []ResourceMetric{
					{
						ResourceID: "water",
						Unit:       "m3",
						Quantity:   strPtr("28"),
						PerM2:      strPtr("0.233333"),
						PerVisitor: strPtr("0.035"),
						Cost:       strPtr("1693.44"),
						CostStatus: "complete",
						Priority:   strPtr("302.40"),
						Status:     "check_consumption",
					},
					{
						ResourceID: "EL",
						Unit:       "kWh",
						Status:     "no_meter",
						CostStatus: "no_meter",
					},
				},
			},
		},
		Summary: OverviewSummary{
			Branches: 1,
			Ranked:   1,
			Priority: strPtr("302.40"),
		},
	}

	works := []Report261Work{
		{
			ID:             "w-1",
			BranchID:       "branch-b",
			Title:          "Поверка счётчика воды",
			WorkType:       "verification",
			Status:         "assigned",
			DueDate:        "2026-11-15",
			ResourceID:     "water",
			Period:         "2026-10",
			EffectRub:      "302.40",
			Recommendation: "Проверить узел учёта",
		},
		{
			ID:         "w-foreign",
			BranchID:   "foreign-branch",
			Title:      "=CMD() скрытая работа",
			WorkType:   "repair",
			Status:     "requested",
			ResourceID: "EL",
		},
	}

	xlsxBytes, media, err := ExportReport261(overview, nil, works, map[string]string{"verification": "Поверка прибора"}, "all", "xlsx")
	if err != nil {
		t.Fatalf("ExportReport261 xlsx failed: %v", err)
	}
	if media != metering.ExcelMediaType {
		t.Fatalf("unexpected media type: %s", media)
	}
	zr, err := zip.NewReader(bytes.NewReader(xlsxBytes), int64(len(xlsxBytes)))
	if err != nil {
		t.Fatalf("invalid xlsx zip: %v", err)
	}
	files := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name] = string(raw)
	}
	workbook := files["xl/workbook.xml"]
	for _, name := range []string{"Сводка 261-ФЗ", "Потребление объектов", "Мероприятия (ст. 25)"} {
		if !strings.Contains(workbook, name) {
			t.Fatalf("workbook missing sheet %q: %s", name, workbook)
		}
	}
	if !strings.Contains(files["xl/worksheets/sheet1.xml"], "1693.44") {
		t.Fatalf("summary sheet missing cost total: %s", files["xl/worksheets/sheet1.xml"])
	}
	if !strings.Contains(files["xl/worksheets/sheet2.xml"], "ОПС Б") || !strings.Contains(files["xl/worksheets/sheet2.xml"], "Нет прибора учёта (ст. 13)") {
		t.Fatalf("consumption sheet missing expected branch/status")
	}
	if !strings.Contains(files["xl/worksheets/sheet3.xml"], "Поверка счётчика воды") || strings.Contains(files["xl/worksheets/sheet3.xml"], "w-foreign") {
		t.Fatalf("works sheet filtering mismatch: %s", files["xl/worksheets/sheet3.xml"])
	}

	csvBytes, csvMedia, err := ExportReport261(overview, nil, works, nil, "consumption", "csv")
	if err != nil {
		t.Fatalf("ExportReport261 csv failed: %v", err)
	}
	if csvMedia != metering.CSVMediaType {
		t.Fatalf("unexpected csv media type: %s", csvMedia)
	}
	csvText := string(csvBytes)
	if !strings.Contains(csvText, "1693,44") || !strings.Contains(csvText, "ОПС Б") {
		t.Fatalf("unexpected csv content: %s", csvText)
	}

	if _, _, err := ExportReport261(overview, nil, works, nil, "bad", "xlsx"); err == nil {
		t.Fatalf("expected error for invalid section")
	}
	if _, _, err := ExportReport261(overview, nil, works, nil, "all", "pdf"); err == nil {
		t.Fatalf("expected error for invalid format")
	}
}

func TestReport261UsesCurrentAssessmentAndKeepsUnknownEffects(t *testing.T) {
	metric := ResourceMetric{ResourceID: "EL", Unit: "kWh", Quantity: strPtr("100"), CostStatus: "complete"}
	row := OverviewRow{Branch: registry.Branch{ID: "tas", Name: "Таскино"}, EfficiencyIndex: strPtr("702.23"), Metrics: []ResourceMetric{metric}}
	overview := Overview{Period: "2026-10", Resources: []registry.Resource{{ID: "EL", Name: "Электроэнергия"}}, Rows: []OverviewRow{row}}
	assessments := map[string]ElectricityDeviation{"tas": {Status: "assessed", ActualKWh: strPtr("100.0"), Index: strPtr("102.56")}}
	decode := func(raw []byte) [][]string {
		t.Helper()
		r := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(raw), "\ufeff")))
		r.Comma = ';'
		r.FieldsPerRecord = -1
		rows, err := r.ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	column := func(rows [][]string, name string) int {
		t.Helper()
		for i, title := range rows[0] {
			if title == name {
				return i
			}
		}
		t.Fatalf("missing column %q", name)
		return -1
	}
	for _, tc := range []struct{ name, status, quantity, wantIndex, wantStatus string }{
		{"current", "assessed", "100", "102,56", "Оценено по своей истории"},
		{"zero", "unconfirmed_zero", "100", "", "Нулевой расход требует сверки"},
		{"confirmed zero", "confirmed_zero", "100", "", "Нулевой расход подтверждён"},
		{"missing baseline", "insufficient_baseline", "100", "", "Недостаточно базовой истории"},
		{"incomplete current", "incomplete_current_data", "100", "", "Неполные текущие данные"},
		{"changed reading", "assessed", "101", "", "Данные изменились, повторите выгрузку"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assessments["tas"] = ElectricityDeviation{Status: tc.status, ActualKWh: strPtr(tc.quantity), Index: strPtr("102.56")}
			raw, _, err := ExportReport261(overview, assessments, nil, nil, "consumption", "csv")
			if err != nil {
				t.Fatal(err)
			}
			rows := decode(raw)
			if got := rows[1][column(rows, "Индекс расхода к своей истории (EL)")]; got != tc.wantIndex {
				t.Fatalf("index=%q want %q", got, tc.wantIndex)
			}
			if got := rows[1][column(rows, "Статус оценки EL")]; got != tc.wantStatus {
				t.Fatalf("status=%q want %q", got, tc.wantStatus)
			}
			if strings.Contains(string(raw), "702,23") {
				t.Fatal("legacy index leaked")
			}
		})
	}
	assessments["tas"] = ElectricityDeviation{Status: "assessed", ActualKWh: strPtr("100"), Index: strPtr("102.56")}
	raw, _, err := ExportReport261(overview, assessments, nil, nil, "summary", "csv")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "1 (индекс > 120: 0)") || strings.Contains(string(raw), "потенциал") {
		t.Fatal("summary used legacy count or promises savings")
	}
	xlsx, _, err := ExportReport261(overview, assessments, nil, nil, "all", "xlsx")
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(xlsx), int64(len(xlsx)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range zr.File {
		if f.Name != "xl/worksheets/sheet2.xml" {
			continue
		}
		r, _ := f.Open()
		content, _ := io.ReadAll(r)
		r.Close()
		if !strings.Contains(string(content), "102.56") || strings.Contains(string(content), "702.23") {
			t.Fatal("XLSX differs from current assessment")
		}
	}
	works := []Report261Work{{ID: "unknown-effect", BranchID: "tas", Priority: "999.99"}, {ID: "conditional-effect", BranchID: "tas", EffectRub: "20.50", EffectAssumption: "Только при подтверждённой причине"}}
	raw, _, err = ExportReport261(overview, assessments, works, nil, "works", "csv")
	if err != nil {
		t.Fatal(err)
	}
	rows := decode(raw)
	effect := column(rows, "Условная оценка эффекта, руб./мес.")
	for _, work := range rows[1:] {
		if work[0] == "unknown-effect" && work[effect] != "" {
			t.Fatal("priority became savings")
		}
		if work[0] == "conditional-effect" && (work[effect] != "20,50" || work[effect+1] != "Только при подтверждённой причине") {
			t.Fatal("conditional effect lost its assumption")
		}
	}
}
