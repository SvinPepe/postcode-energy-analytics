package metering

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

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

func TestRecordSQL(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := Store{DB: db}
	ctx := context.Background()

	// Conflicting duplicates in the same batch must fail before hitting DB.
	_, err = s.Record(ctx, "branch-b", []Reading{
		{MeterID: "water-b-01", Date: "2026-10-31", Value: "1268"},
		{MeterID: "water-b-01", Date: "2026-10-31", Value: "1269"},
	}, false)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict on intra-batch mismatch, got %v", err)
	}

	// Identical duplicates in the same batch are deduplicated into one insert.
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT meter_id,unit FROM meters").
		WithArgs("branch-b", "water-b-01").
		WillReturnRows(sqlmock.NewRows([]string{"meter_id", "unit"}).AddRow("water-b-01", "м³"))
	mock.ExpectQuery("SELECT value=\\$3::numeric FROM readings").
		WithArgs("water-b-01", "2026-10-31", "1268").
		WillReturnError(sql.ErrNoRows)
	mock.ExpectExec("INSERT INTO readings VALUES").
		WithArgs("water-b-01", "2026-10-31", "1268").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	res, err := s.Record(ctx, "branch-b", []Reading{
		{MeterID: "water-b-01", Date: "2026-10-31", Value: "1268"},
		{MeterID: "water-b-01", Date: "2026-10-31", Value: "1268.00"},
	}, false)
	if err != nil || res != (ImportResult{Inserted: 1}) {
		t.Fatalf("deduplicated Record = %+v, %v", res, err)
	}

	// Replace=true updates differing value.
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT meter_id,unit FROM meters").
		WithArgs("branch-b", "water-b-01").
		WillReturnRows(sqlmock.NewRows([]string{"meter_id", "unit"}).AddRow("water-b-01", "м³"))
	mock.ExpectQuery("SELECT value=\\$3::numeric FROM readings").
		WithArgs("water-b-01", "2026-10-31", "1260").
		WillReturnRows(sqlmock.NewRows([]string{"same"}).AddRow(false))
	mock.ExpectExec("UPDATE readings SET value=\\$3").
		WithArgs("water-b-01", "2026-10-31", "1260").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	res, err = s.Record(ctx, "branch-b", []Reading{{MeterID: "water-b-01", Date: "2026-10-31", Value: "1260"}}, true)
	if err != nil || res != (ImportResult{Updated: 1}) {
		t.Fatalf("update Record = %+v, %v", res, err)
	}

	// Replace=false returns ErrConflict on differing value.
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT meter_id,unit FROM meters").
		WithArgs("branch-b", "water-b-01").
		WillReturnRows(sqlmock.NewRows([]string{"meter_id", "unit"}).AddRow("water-b-01", "м³"))
	mock.ExpectQuery("SELECT value=\\$3::numeric FROM readings").
		WithArgs("water-b-01", "2026-10-31", "1261").
		WillReturnRows(sqlmock.NewRows([]string{"same"}).AddRow(false))
	mock.ExpectRollback()

	if _, err := s.Record(ctx, "branch-b", []Reading{{MeterID: "water-b-01", Date: "2026-10-31", Value: "1261"}}, false); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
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
	mock.ExpectQuery("SELECT reading_date::text,value::text FROM readings").
		WithArgs("water-b-01", "2026-09-30", "2026-10-31").
		WillReturnRows(sqlmock.NewRows([]string{"reading_date", "value"}).
			AddRow("2026-09-30", "1240").
			AddRow("2026-10-31", "1268"))
	mock.ExpectCommit()

	calc, err := s.Calculation(ctx, Key{"branch-b", "water", "2026-10"})
	if err != nil || calc.Quantity == nil || *calc.Quantity != "28" || calc.Cost == nil || *calc.Cost != "1693.44" {
		t.Fatalf("Calculation = %+v, %v", calc, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
