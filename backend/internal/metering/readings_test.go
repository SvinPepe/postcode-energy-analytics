package metering

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"golang.org/x/text/encoding/charmap"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestParseCSV(t *testing.T) {
	validWithBOM := "\uFEFFbranch_id,meter_id,reading_date,reading_value,unit\nbranch-b,water-b-01,2026-10-31,1268,м³\n"
	rows, err := ParseCSV(strings.NewReader(validWithBOM), "branch-b")
	if err != nil || len(rows) != 1 || rows[0].Value != "1268" {
		t.Fatalf("ParseCSV BOM = %+v, %v", rows, err)
	}
	badCases := []string{
		"wrong,header,only\n",
		"branch_id,meter_id,reading_date,reading_value,unit\n",
		"branch_id,meter_id,reading_date,reading_value,unit\nbranch-a,water-a-01,2026-10-31,10,м³\n",
		"branch_id,meter_id,reading_date,reading_value,unit\nbranch-b,water-b-01,2026-10-31,10,\n",
	}
	for _, raw := range badCases {
		if _, err := ParseCSV(strings.NewReader(raw), "branch-b"); !errors.Is(err, ErrInvalid) {
			t.Fatalf("expected ErrInvalid for %q, got %v", raw, err)
		}
	}
}

func TestParseExcelCSVWindows1251(t *testing.T) {
	data, err := charmap.Windows1251.NewEncoder().String("branch_id;meter_id;reading_date;reading_value;unit\r\nbranch-b;прибор;2026-10-31;12,50;m3\r\n")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := ParseCSV(strings.NewReader(data), "branch-b")
	if err != nil || len(rows) != 1 || rows[0].MeterID != "прибор" || rows[0].Value != "12.50" {
		t.Fatalf("Windows-1251 CSV = %+v, %v", rows, err)
	}
}

func TestRecordSQL(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := Store{DB: db}
	ctx := context.Background()
	const author = "6f1c2c8e-0000-4000-8000-000000000001"
	meterRow := func() {
		mock.ExpectExec("SELECT pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectQuery("SELECT meter_id,unit,resource_id FROM meters").
			WithArgs("branch-b", "water-b-01").
			WillReturnRows(sqlmock.NewRows([]string{"meter_id", "unit", "resource_id"}).AddRow("water-b-01", "м³", "water"))
	}
	// Each stored month bounded by the reading is recalculated in the same transaction.
	// The mock has no meters left for the key, so the stored row is removed.
	refreshed := func(periods ...string) {
		for _, p := range periods {
			mock.ExpectQuery("SELECT meter_id,unit FROM meters WHERE branch_id=\\$1 AND resource_id=\\$2").
				WithArgs("branch-b", "water").
				WillReturnRows(sqlmock.NewRows([]string{"meter_id", "unit"}))
			mock.ExpectExec("DELETE FROM monthly_usage").
				WithArgs("branch-b", "water", p).
				WillReturnResult(sqlmock.NewResult(0, 1))
		}
	}
	existing := func(value string, rows *sqlmock.Rows, err error) {
		q := mock.ExpectQuery("SELECT value::text,value=\\$3::numeric FROM readings").WithArgs("water-b-01", "2026-10-31", value)
		if err != nil {
			q.WillReturnError(err)
			return
		}
		q.WillReturnRows(rows)
	}
	const previous, next = "reading_date<\\$2", "r.reading_date>\\$2 ORDER BY r.reading_date LIMIT"
	neighbor := func(query string, row ...string) {
		q := mock.ExpectQuery(query).WithArgs("water-b-01", "2026-10-31")
		if row == nil {
			q.WillReturnError(sql.ErrNoRows)
			return
		}
		q.WillReturnRows(sqlmock.NewRows([]string{"reading_date", "value"}).AddRow(row[0], row[1]))
	}

	// Conflicting duplicates in the same batch must fail before hitting DB.
	_, err = s.Record(ctx, author, "branch-b", []Reading{
		{MeterID: "water-b-01", Date: "2026-10-31", Value: "1268"},
		{MeterID: "water-b-01", Date: "2026-10-31", Value: "1269"},
	}, false)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict on intra-batch mismatch, got %v", err)
	}

	// Identical duplicates are deduplicated into one insert with one revision.
	mock.ExpectBegin()
	meterRow()
	existing("1268", nil, sql.ErrNoRows)
	neighbor(previous, "2026-09-30", "1240")
	neighbor(next)
	mock.ExpectExec("INSERT INTO readings VALUES").
		WithArgs("water-b-01", "2026-10-31", "1268").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("INSERT INTO reading_revisions").
		WithArgs("water-b-01", "2026-10-31", sql.NullString{}, "1268", author).
		WillReturnResult(sqlmock.NewResult(1, 1))
	refreshed("2026-10", "2026-11")
	mock.ExpectCommit()

	res, err := s.Record(ctx, author, "branch-b", []Reading{
		{MeterID: "water-b-01", Date: "2026-10-31", Value: "1268"},
		{MeterID: "water-b-01", Date: "2026-10-31", Value: "1268.00"},
	}, false)
	if err != nil || res != (ImportResult{Inserted: 1}) {
		t.Fatalf("deduplicated Record = %+v, %v", res, err)
	}

	// Replace=true updates a differing value and keeps the old one in the revision.
	mock.ExpectBegin()
	meterRow()
	existing("1260", sqlmock.NewRows([]string{"value", "same"}).AddRow("1268", false), nil)
	neighbor(previous, "2026-09-30", "1240")
	neighbor(next)
	mock.ExpectExec("UPDATE readings SET value=\\$3").
		WithArgs("water-b-01", "2026-10-31", "1260").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("INSERT INTO reading_revisions").
		WithArgs("water-b-01", "2026-10-31", sql.NullString{String: "1268", Valid: true}, "1260", author).
		WillReturnResult(sqlmock.NewResult(1, 1))
	refreshed("2026-10", "2026-11")
	mock.ExpectCommit()

	res, err = s.Record(ctx, author, "branch-b", []Reading{{MeterID: "water-b-01", Date: "2026-10-31", Value: "1260"}}, true)
	if err != nil || res != (ImportResult{Updated: 1}) {
		t.Fatalf("update Record = %+v, %v", res, err)
	}

	// A value below the previous cumulative reading is refused with both numbers.
	mock.ExpectBegin()
	meterRow()
	existing("1230", sqlmock.NewRows([]string{"value", "same"}).AddRow("1268", false), nil)
	neighbor(previous, "2026-09-30", "1240")
	mock.ExpectRollback()
	_, err = s.Record(ctx, author, "branch-b", []Reading{{MeterID: "water-b-01", Date: "2026-10-31", Value: "1230"}}, true)
	if !errors.Is(err, ErrOrder) || !strings.Contains(err.Error(), "на 2026-09-30 записано 1240, введено 1230") {
		t.Fatalf("expected ErrOrder with details, got %v", err)
	}

	// A value above the next cumulative reading is refused too.
	mock.ExpectBegin()
	meterRow()
	existing("1400", nil, sql.ErrNoRows)
	neighbor(previous, "2026-09-30", "1240")
	neighbor(next, "2026-11-30", "1300")
	mock.ExpectRollback()
	if _, err := s.Record(ctx, author, "branch-b", []Reading{{MeterID: "water-b-01", Date: "2026-10-31", Value: "1400"}}, false); !errors.Is(err, ErrOrder) {
		t.Fatalf("expected ErrOrder above next reading, got %v", err)
	}

	// Replace=false returns ErrConflict on differing value.
	mock.ExpectBegin()
	meterRow()
	existing("1261", sqlmock.NewRows([]string{"value", "same"}).AddRow("1268", false), nil)
	mock.ExpectRollback()

	if _, err := s.Record(ctx, author, "branch-b", []Reading{{MeterID: "water-b-01", Date: "2026-10-31", Value: "1261"}}, false); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAffectedPeriods(t *testing.T) {
	cases := map[string][]string{
		"2026-10-31": {"2026-10", "2026-11"},
		"2026-12-31": {"2026-12", "2027-01"},
		"2026-10-15": {"2026-10"},
		"2026-10-01": {"2026-10"},
	}
	for date, want := range cases {
		got, err := affectedPeriods(date)
		if err != nil || strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("affectedPeriods(%s) = %v, %v; want %v", date, got, err, want)
		}
	}
	if _, err := affectedPeriods("31.10.2026"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad date = %v, want ErrInvalid", err)
	}
}

func TestCalculationSQLGuards(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := Store{DB: db}
	ctx := context.Background()

	// A missing resource is a bad request, not "no meters found".
	if _, err := s.Calculation(ctx, Key{"branch-b", "", "2026-10"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("missing resource = %v, want ErrInvalid", err)
	}

	// Incompatible units across meters must return an error.
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT meter_id,unit FROM meters").
		WithArgs("branch-b", "water").
		WillReturnRows(sqlmock.NewRows([]string{"meter_id", "unit"}).
			AddRow("m1", "м³").
			AddRow("m2", "л"))
	mock.ExpectRollback()
	if _, err := s.Calculation(ctx, Key{"branch-b", "water", "2026-10"}); err == nil || !strings.Contains(err.Error(), "incompatible meter units") {
		t.Fatalf("expected incompatible units error, got %v", err)
	}

	// Successful SQL query verifies consumer_category and includes_vat filtering.
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT meter_id,unit FROM meters").
		WithArgs("branch-b", "water").
		WillReturnRows(sqlmock.NewRows([]string{"meter_id", "unit"}).AddRow("water-b-01", "м³"))
	mock.ExpectQuery("t.consumer_category=b.consumer_category AND t.includes_vat=b.includes_vat").
		WithArgs("branch-b", "water", "м³", "2026-09-30", "2026-10-31").
		WillReturnRows(sqlmock.NewRows([]string{"tariff_id", "rate", "valid_from", "valid_until", "source", "consumer_category", "includes_vat"}).
			AddRow("msk-water-oct", "60.48", "2026-10-01", "2027-01-01", "https://mos.ru", "Прочие потребители", false))
	mock.ExpectQuery("SELECT r.reading_date::text,r.value::text,e.kind,e.previous_final::text").
		WithArgs("water-b-01", "2026-09-30", "2026-10-31").
		WillReturnRows(sqlmock.NewRows([]string{"reading_date", "value", "kind", "previous_final"}).
			AddRow("2026-09-30", "1240", nil, nil).
			AddRow("2026-10-31", "1268", nil, nil))
	mock.ExpectCommit()

	calc, err := s.Calculation(ctx, Key{"branch-b", "water", "2026-10"})
	if err != nil || calc.Quantity == nil || *calc.Quantity != "28" || calc.Cost == nil || *calc.Cost != "1693.44" {
		t.Fatalf("Calculation = %+v, %v", calc, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
