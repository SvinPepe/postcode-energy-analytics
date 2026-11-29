package metering

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

const readingCSVHeader = "branch_id,meter_id,reading_date,reading_value,unit"

type ImportRow struct {
	Line    int    `json:"line"`
	MeterID string `json:"meter_id,omitempty"`
	Date    string `json:"reading_date,omitempty"`
	Status  string `json:"status"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

type ImportReport struct {
	ImportResult
	Rejected int         `json:"rejected"`
	Rows     []ImportRow `json:"rows"`
}

type csvReading struct {
	report  ImportRow
	reading Reading
}

func (r *csvReading) reject(code, message string) {
	r.report.Status, r.report.Code, r.report.Message = "rejected", code, message
}

func readCSV(input io.Reader, branch string) ([]csvReading, error) {
	data, err := io.ReadAll(input)
	if err != nil {
		return nil, err
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	if !utf8.Valid(data) {
		data, err = charmap.Windows1251.NewDecoder().Bytes(data)
		if err != nil {
			return nil, ErrInvalid
		}
	}
	header, _, _ := bytes.Cut(data, []byte("\n"))
	reader := csv.NewReader(bytes.NewReader(data))
	if bytes.Contains(header, []byte(";")) {
		reader.Comma = ';'
	}
	columns, err := reader.Read()
	if err != nil || len(columns) != 5 || strings.Join(columns, ",") != readingCSVHeader {
		return nil, ErrInvalid
	}
	var rows []csvReading
	for {
		fields, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if len(rows) >= 10000 {
			return nil, ErrInvalid
		}
		var row csvReading
		var parseError *csv.ParseError
		if errors.As(err, &parseError) {
			row.report.Line = parseError.StartLine
			row.reject("invalid_csv_row", "Некорректная строка CSV")
		} else if err != nil {
			return nil, err
		} else {
			row.report.Line, _ = reader.FieldPos(0)
			for i := range fields {
				fields[i] = strings.TrimSpace(fields[i])
			}
			if reader.Comma == ';' {
				fields[3] = strings.Replace(fields[3], ",", ".", 1)
			}
			row.reading = Reading{MeterID: fields[1], Date: fields[2], Value: fields[3], importUnit: fields[4]}
			row.report.MeterID, row.report.Date = fields[1], fields[2]
			row.validate(branch, fields[0])
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil, ErrInvalid
	}
	return rows, nil
}

func (r *csvReading) validate(branch, rowBranch string) {
	_, dateError := time.Parse(time.DateOnly, r.reading.Date)
	switch {
	case rowBranch != branch:
		r.reject("branch_meter_mismatch", "Строка относится к другому отделению")
	case r.reading.MeterID == "":
		r.reject("unknown_meter", "Не указан прибор")
	case dateError != nil:
		r.reject("invalid_iso_date", "Укажите дату в формате ГГГГ-ММ-ДД")
	case strings.HasPrefix(r.reading.Value, "-") && number.MatchString(r.reading.Value[1:]):
		r.reject("negative_reading", "Показание не может быть отрицательным")
	case !number.MatchString(r.reading.Value):
		r.reject("invalid_number", "Некорректное числовое значение")
	case r.reading.importUnit == "":
		r.reject("wrong_unit", "Укажите единицу измерения")
	}
}

// ParseCSV preserves the legacy all-or-nothing import contract.
func ParseCSV(input io.Reader, branch string) ([]Reading, error) {
	rows, err := readCSV(input, branch)
	if err != nil {
		return nil, err
	}
	readings := make([]Reading, 0, len(rows))
	for _, row := range rows {
		if row.report.Code != "" {
			return nil, ErrInvalid
		}
		readings = append(readings, row.reading)
	}
	return readings, nil
}

// ImportCSV accepts the first valid row for each meter and day. Expected data
// errors become row results, while database failures roll back the whole write.
func (s Store) ImportCSV(ctx context.Context, author, branch string, input io.Reader) (ImportReport, error) {
	rows, err := readCSV(input, branch)
	if err != nil {
		return ImportReport{}, err
	}
	report := ImportReport{Rows: make([]ImportRow, 0, len(rows))}
	err = s.writeTransaction(ctx, func(tx *sql.Tx) error {
		type rowKey struct{ meter, date string }
		accepted := make(map[rowKey]struct{})
		var changed []Key
		for i := range rows {
			row := &rows[i]
			if row.report.Code == "" {
				r := row.reading
				status, keys, err := saveReading(ctx, tx, author, branch, r, false)
				switch {
				case errors.Is(err, errUnknownMeter):
					row.reject("unknown_meter", "Прибор не найден в отделении")
				case errors.Is(err, errWrongUnit):
					row.reject("wrong_unit", "Единица измерения не совпадает с прибором")
				case errors.Is(err, ErrOrder):
					row.reject("counter_decreased", err.Error())
				case errors.Is(err, ErrConflict):
					row.reject("conflicting_reading", "На эту дату уже записано другое значение")
				case err != nil:
					return err
				default:
					key := rowKey{r.MeterID, r.Date}
					row.report.Status = string(status)
					if _, duplicate := accepted[key]; duplicate {
						row.report.Code, row.report.Message = "duplicate_of_first_row", "Совпадает с первой принятой строкой файла"
					} else {
						accepted[key] = struct{}{}
					}
					report.count(status)
					changed = append(changed, keys...)
				}
			}
			if row.report.Status == "rejected" {
				report.Rejected++
			}
			report.Rows = append(report.Rows, row.report)
		}
		return refresh(ctx, tx, changed)
	})
	if err != nil {
		return ImportReport{}, err
	}
	return report, nil
}
