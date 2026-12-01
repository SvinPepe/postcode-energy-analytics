package analytics

import (
	"archive/zip"
	"bytes"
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

	xlsxBytes, media, err := ExportReport261(overview, works, map[string]string{"verification": "Поверка прибора"}, "all", "xlsx")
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

	csvBytes, csvMedia, err := ExportReport261(overview, works, nil, "consumption", "csv")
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

	if _, _, err := ExportReport261(overview, works, nil, "bad", "xlsx"); err == nil {
		t.Fatalf("expected error for invalid section")
	}
	if _, _, err := ExportReport261(overview, works, nil, "all", "pdf"); err == nil {
		t.Fatalf("expected error for invalid format")
	}
}
