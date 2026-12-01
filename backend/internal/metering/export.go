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

// ExportCell represents a single cell in a CSV or XLSX export table.
type ExportCell struct {
	Text    string
	Numeric bool
}

// ExportSheet represents a named worksheet in an XLSX workbook.
type ExportSheet struct {
	Name string
	Rows [][]ExportCell
}

// ExportText builds a row of text cells.
func ExportText(values ...string) []ExportCell {
	row := make([]ExportCell, 0, len(values))
	for _, text := range values {
		row = append(row, ExportCell{Text: text})
	}
	return row
}

// ExportNumber builds a numeric cell or an empty cell when value is nil.
func ExportNumber(value *string) ExportCell {
	if value == nil {
		return ExportCell{}
	}
	return ExportCell{Text: *value, Numeric: true}
}

// Export contains the selected month's totals and meter contributions or the
// source readings (including the opening boundary used by the calculation).
func (calc Calculation) Export(kind, format string) ([]byte, string, error) {
	var rows [][]ExportCell
	switch kind {
	case "calculation":
		rows = [][]ExportCell{ExportText("Объект", "Ресурс", "Месяц", "Прибор", "Единица", "Расход", "Стоимость, руб.", "Полнота расхода", "Статус стоимости", "Идентификатор расчёта")}
		add := func(meter string, quantity, cost *string, coverage, status string) {
			row := ExportText(calc.BranchID, calc.ResourceID, calc.Period, meter, calc.Unit)
			row = append(row, ExportNumber(quantity), ExportNumber(cost))
			rows = append(rows, append(row, ExportText(coverage, status, calc.ID)...))
		}
		add("", calc.Quantity, calc.Cost, calc.Coverage, calc.CostStatus)
		for _, meter := range calc.Meters {
			add(meter.MeterID, meter.Quantity, meter.Cost, meter.Coverage, meter.CostStatus)
		}
	case "readings":
		rows = [][]ExportCell{ExportText("Объект", "Ресурс", "Прибор", "Дата", "Единица", "Показание", "Событие", "Закрывающее показание")}
		for _, meter := range calc.Meters {
			events := make(map[string]CounterEvent, len(meter.Events))
			for _, event := range meter.Events {
				events[event.Date] = event
			}
			for _, reading := range meter.Readings {
				row := ExportText(calc.BranchID, calc.ResourceID, meter.MeterID, reading.Date, calc.Unit)
				row = append(row, ExportNumber(&reading.Value))
				event, ok := events[reading.Date]
				row = append(row, ExportCell{Text: event.Kind})
				if ok {
					row = append(row, ExportNumber(&event.PreviousFinal))
				} else {
					row = append(row, ExportCell{})
				}
				rows = append(rows, row)
			}
		}
	default:
		return nil, "", ErrInvalid
	}
	switch format {
	case "csv":
		data, err := ExportCSV(rows)
		return data, CSVMediaType, err
	case "xlsx":
		data, err := ExportXLSX(ExportSheet{Name: "Учёт", Rows: rows})
		return data, ExcelMediaType, err
	default:
		return nil, "", ErrInvalid
	}
}

// ExportCSV serializes table rows into a semicolon-delimited UTF-8 BOM CSV for Russian Excel.
func ExportCSV(rows [][]ExportCell) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("\uFEFF")
	out := csv.NewWriter(&buf)
	out.Comma = ';'
	out.UseCRLF = true
	for _, cells := range rows {
		row := make([]string, len(cells))
		for i, cell := range cells {
			text := cell.Text
			if cell.Numeric {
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

func xlsxColName(col int) string {
	name := ""
	for n := col + 1; n > 0; {
		n--
		name = string(rune('A'+(n%26))) + name
		n /= 26
	}
	return name
}

func sanitizeSheetName(name string, index int) string {
	clean := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`:\/?*[]`, r) {
			return ' '
		}
		return r
	}, strings.TrimSpace(name))
	if clean == "" {
		return fmt.Sprintf("Лист %d", index)
	}
	runes := []rune(clean)
	if len(runes) > 31 {
		return string(runes[:31])
	}
	return clean
}

func isExcelNumeric(text string) bool {
	if text == "" {
		return false
	}
	s := strings.TrimPrefix(text, "-")
	if s == "" {
		return false
	}
	dots := 0
	digits := 0
	for _, r := range s {
		if r == '.' {
			dots++
			if dots > 1 {
				return false
			}
			continue
		}
		if r < '0' || r > '9' {
			return false
		}
		if r != '0' {
			digits++
		}
	}
	_ = digits
	trimmed := strings.Trim(strings.ReplaceAll(s, ".", ""), "0")
	return len(trimmed) <= 15
}

// ExportXLSX serializes one or more named worksheets into a valid OOXML workbook.
func ExportXLSX(sheets ...ExportSheet) ([]byte, error) {
	if len(sheets) == 0 {
		return nil, ErrInvalid
	}
	var contentTypes, workbookSheets, workbookRels bytes.Buffer
	contentTypes.WriteString(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-officedocument.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>`)
	workbookSheets.WriteString(`<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>`)
	workbookRels.WriteString(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)

	type zipPart struct{ path, content string }
	parts := make([]zipPart, 0, len(sheets))
	for i, s := range sheets {
		idx := i + 1
		var sheet bytes.Buffer
		sheet.WriteString(`<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
		for rowIdx, cells := range s.Rows {
			fmt.Fprintf(&sheet, `<row r="%d">`, rowIdx+1)
			for col, cell := range cells {
				ref := fmt.Sprintf("%s%d", xlsxColName(col), rowIdx+1)
				if cell.Numeric && isExcelNumeric(cell.Text) {
					fmt.Fprintf(&sheet, `<c r="%s"><v>%s</v></c>`, ref, cell.Text)
					continue
				}
				fmt.Fprintf(&sheet, `<c r="%s" t="inlineStr"><is><t xml:space="preserve">`, ref)
				if err := xml.EscapeText(&sheet, []byte(cell.Text)); err != nil {
					return nil, err
				}
				sheet.WriteString("</t></is></c>")
			}
			sheet.WriteString("</row>")
		}
		sheet.WriteString("</sheetData></worksheet>")

		fmt.Fprintf(&contentTypes, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, idx)
		workbookSheets.WriteString(`<sheet name="`)
		if err := xml.EscapeText(&workbookSheets, []byte(sanitizeSheetName(s.Name, idx))); err != nil {
			return nil, err
		}
		fmt.Fprintf(&workbookSheets, `" sheetId="%d" r:id="rId%d"/>`, idx, idx)
		fmt.Fprintf(&workbookRels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, idx, idx)
		parts = append(parts, zipPart{fmt.Sprintf("xl/worksheets/sheet%d.xml", idx), sheet.String()})
	}
	contentTypes.WriteString(`</Types>`)
	workbookSheets.WriteString(`</sheets></workbook>`)
	workbookRels.WriteString(`</Relationships>`)

	allParts := append([]zipPart{
		{"[Content_Types].xml", contentTypes.String()},
		{"_rels/.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", workbookSheets.String()},
		{"xl/_rels/workbook.xml.rels", workbookRels.String()},
	}, parts...)

	var result bytes.Buffer
	book := zip.NewWriter(&result)
	for _, file := range allParts {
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
