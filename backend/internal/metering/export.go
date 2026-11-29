package metering

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"strings"
)

const (
	CSVMediaType   = "text/csv; charset=utf-8"
	ExcelMediaType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
)

type exportCell struct {
	text    string
	numeric bool
}

func exportText(values ...string) []exportCell {
	row := make([]exportCell, 0, len(values))
	for _, text := range values {
		row = append(row, exportCell{text: text})
	}
	return row
}

func exportNumber(value *string) exportCell {
	if value == nil {
		return exportCell{}
	}
	return exportCell{text: *value, numeric: true}
}

// Export contains the selected month's totals and meter contributions or the
// source readings (including the opening boundary used by the calculation).
func (calc Calculation) Export(kind, format string) ([]byte, string, error) {
	var rows [][]exportCell
	switch kind {
	case "calculation":
		rows = [][]exportCell{exportText("Отделение", "Ресурс", "Месяц", "Прибор", "Единица", "Расход", "Стоимость, руб.", "Полнота расхода", "Статус стоимости", "Идентификатор расчёта")}
		add := func(meter string, quantity, cost *string, coverage, status string) {
			row := exportText(calc.BranchID, calc.ResourceID, calc.Period, meter, calc.Unit)
			row = append(row, exportNumber(quantity), exportNumber(cost))
			rows = append(rows, append(row, exportText(coverage, status, calc.ID)...))
		}
		add("", calc.Quantity, calc.Cost, calc.Coverage, calc.CostStatus)
		for _, meter := range calc.Meters {
			add(meter.MeterID, meter.Quantity, meter.Cost, meter.Coverage, meter.CostStatus)
		}
	case "readings":
		rows = [][]exportCell{exportText("Отделение", "Ресурс", "Прибор", "Дата", "Единица", "Показание", "Событие", "Закрывающее показание")}
		for _, meter := range calc.Meters {
			events := make(map[string]CounterEvent, len(meter.Events))
			for _, event := range meter.Events {
				events[event.Date] = event
			}
			for _, reading := range meter.Readings {
				row := exportText(calc.BranchID, calc.ResourceID, meter.MeterID, reading.Date, calc.Unit)
				row = append(row, exportNumber(&reading.Value))
				event, ok := events[reading.Date]
				row = append(row, exportCell{text: event.Kind})
				if ok {
					row = append(row, exportNumber(&event.PreviousFinal))
				} else {
					row = append(row, exportCell{})
				}
				rows = append(rows, row)
			}
		}
	default:
		return nil, "", ErrInvalid
	}
	switch format {
	case "csv":
		data, err := exportCSV(rows)
		return data, CSVMediaType, err
	case "xlsx":
		data, err := exportXLSX(rows)
		return data, ExcelMediaType, err
	default:
		return nil, "", ErrInvalid
	}
}

func exportCSV(rows [][]exportCell) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("\uFEFF")
	out := csv.NewWriter(&buf)
	out.Comma = ';'
	out.UseCRLF = true
	for _, cells := range rows {
		row := make([]string, len(cells))
		for i, cell := range cells {
			text := cell.text
			if cell.numeric {
				text = strings.ReplaceAll(text, ".", ",")
			} else if trimmed := strings.TrimLeft(text, " \t\r\n"); trimmed != "" && strings.ContainsRune("=+-@", rune(trimmed[0])) {
				// Prevent a label or ID from becoming a spreadsheet formula.
				text = "'" + text
			}
			row[i] = text
		}
		if err := out.Write(row); err != nil {
			return nil, err
		}
	}
	out.Flush()
	return buf.Bytes(), out.Error()
}

func exportXLSX(rows [][]exportCell) ([]byte, error) {
	var sheet bytes.Buffer
	sheet.WriteString(`<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	for index, cells := range rows {
		fmt.Fprintf(&sheet, `<row r="%d">`, index+1)
		for col, cell := range cells {
			ref := fmt.Sprintf("%c%d", 'A'+col, index+1)
			// Excel preserves up to 15 significant digits for numeric cells.
			digits := strings.Trim(strings.ReplaceAll(cell.text, ".", ""), "0")
			if cell.numeric && len(digits) <= 15 {
				fmt.Fprintf(&sheet, `<c r="%s"><v>%s</v></c>`, ref, cell.text)
				continue
			}
			fmt.Fprintf(&sheet, `<c r="%s" t="inlineStr"><is><t xml:space="preserve">`, ref)
			if err := xml.EscapeText(&sheet, []byte(cell.text)); err != nil {
				return nil, err
			}
			sheet.WriteString("</t></is></c>")
		}
		sheet.WriteString("</row>")
	}
	sheet.WriteString("</sheetData></worksheet>")

	var result bytes.Buffer
	book := zip.NewWriter(&result)
	files := []struct{ path, content string }{
		{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`},
		{"_rels/.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Учёт" sheetId="1" r:id="rId1"/></sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`},
		{"xl/worksheets/sheet1.xml", sheet.String()},
	}
	for _, file := range files {
		part, err := book.Create(file.path)
		if err != nil {
			return nil, err
		}
		if _, err := part.Write([]byte(file.content)); err != nil {
			return nil, err
		}
	}
	if err := book.Close(); err != nil {
		return nil, err
	}
	return result.Bytes(), nil
}
