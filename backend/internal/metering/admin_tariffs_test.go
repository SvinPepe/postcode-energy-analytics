package metering

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestAdminTariffsAndSaveTariff(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := Store{DB: db}
	ctx := context.Background()

	boolPtr := func(v bool) *bool { return &v }
	validTariff := func() TariffInput {
		return TariffInput{
			RegionID:    "77",
			ResourceID:  "water",
			Category:    "Прочие потребители",
			IncludesVAT: boolPtr(false),
			From:        "2026-10-01",
			Until:       "2027-01-01",
			Rate:        "61.00",
			Source:      "Тестовый тариф",
		}
	}

	// Input validation cases rejected before DB transaction.
	badCases := []struct {
		name  string
		id    string
		alter func(*TariffInput)
	}{
		{"bad id", "bad tariff", func(*TariffInput) {}},
		{"empty category", "t1", func(in *TariffInput) { in.Category = "   " }},
		{"empty source", "t1", func(in *TariffInput) { in.Source = "" }},
		{"nil vat", "t1", func(in *TariffInput) { in.IncludesVAT = nil }},
		{"bad date", "t1", func(in *TariffInput) { in.From = "2026-13-01" }},
		{"from equals until", "t1", func(in *TariffInput) { in.Until = in.From }},
		{"year zero", "t1", func(in *TariffInput) { in.From = "0000-01-01" }},
		{"negative rate", "t1", func(in *TariffInput) { in.Rate = "-1" }},
		{"overlong rate", "t1", func(in *TariffInput) { in.Rate = strings.Repeat("9", 65) }},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			in := validTariff()
			tc.alter(&in)
			if _, err := s.SaveTariff(ctx, tc.id, in, true); !errors.Is(err, ErrInvalid) {
				t.Fatalf("%s = %v, want ErrInvalid", tc.name, err)
			}
		})
	}

	tariffCols := []string{"tariff_id", "region_id", "resource_id", "unit", "consumer_category", "includes_vat", "valid_from", "valid_until", "rate", "source"}
	mock.ExpectQuery("SELECT tariff_id,region_id,resource_id,unit").
		WillReturnRows(sqlmock.NewRows(tariffCols).AddRow(
			"msk-water-oct", "77", "water", "м³", "Прочие потребители", false, "2026-10-01", "2027-01-01", "60.48", "https://mos.ru",
		))
	list, err := s.AdminTariffs(ctx)
	if err != nil || len(list) != 1 || list[0].Rate != "60.48" {
		t.Fatalf("AdminTariffs = %+v, %v", list, err)
	}

	// Overlapping tariff interval maps PG 23P01 to ErrTariffConflict.
	mock.ExpectBegin()
	mock.ExpectExec("SELECT pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT \\$1='77' OR EXISTS").WithArgs("77").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectQuery("SELECT unit FROM resources WHERE resource_id=\\$1").
		WithArgs("water").
		WillReturnRows(sqlmock.NewRows([]string{"unit"}).AddRow("м³"))
	mock.ExpectQuery("INSERT INTO tariffs").
		WithArgs("t-overlap", "77", "water", "м³", "Прочие потребители", false, "2026-10-01", "2027-01-01", "61.00", "Тестовый тариф").
		WillReturnError(&pgconn.PgError{Code: "23P01"})
	mock.ExpectRollback()
	if _, err := s.SaveTariff(ctx, "t-overlap", validTariff(), true); !errors.Is(err, ErrTariffConflict) {
		t.Fatalf("overlap error = %v, want ErrTariffConflict", err)
	}

	// Update refreshes monthly_usage matching both the old and new tariff attributes, deduplicating keys.
	mock.ExpectBegin()
	mock.ExpectExec("SELECT pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT tariff_id,region_id,resource_id,unit").
		WithArgs("msk-water-oct").
		WillReturnRows(sqlmock.NewRows(tariffCols).AddRow(
			"msk-water-oct", "77", "water", "м³", "Прочие потребители", false, "2026-10-01", "2027-01-01", "60.48", "https://mos.ru",
		))
	mock.ExpectQuery("SELECT \\$1='77' OR EXISTS").WithArgs("77").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectQuery("SELECT unit FROM resources WHERE resource_id=\\$1").
		WithArgs("water").
		WillReturnRows(sqlmock.NewRows([]string{"unit"}).AddRow("м³"))
	mock.ExpectQuery("UPDATE tariffs SET region_id=\\$2").
		WithArgs("msk-water-oct", "77", "water", "м³", "Прочие потребители", false, "2026-10-01", "2027-01-01", "61.00", "Тестовый тариф").
		WillReturnRows(sqlmock.NewRows(tariffCols).AddRow(
			"msk-water-oct", "77", "water", "м³", "Прочие потребители", false, "2026-10-01", "2027-01-01", "61.00", "Тестовый тариф",
		))
	// Old tariff matching month.
	mock.ExpectQuery("SELECT u.branch_id,u.resource_id,u.period FROM monthly_usage").
		WithArgs("water", "м³", "77", "Прочие потребители", false, "2026-10-01", "2027-01-01").
		WillReturnRows(sqlmock.NewRows([]string{"branch_id", "resource_id", "period"}).AddRow("branch-b", "water", "2026-10"))
	// New tariff matching month (duplicate key should only calculate once).
	mock.ExpectQuery("SELECT u.branch_id,u.resource_id,u.period FROM monthly_usage").
		WithArgs("water", "м³", "77", "Прочие потребители", false, "2026-10-01", "2027-01-01").
		WillReturnRows(sqlmock.NewRows([]string{"branch_id", "resource_id", "period"}).AddRow("branch-b", "water", "2026-10"))
	mock.ExpectQuery("SELECT meter_id,unit FROM meters WHERE branch_id=\\$1 AND resource_id=\\$2").
		WithArgs("branch-b", "water").
		WillReturnRows(sqlmock.NewRows([]string{"meter_id", "unit"}))
	mock.ExpectExec("DELETE FROM monthly_usage").
		WithArgs("branch-b", "water", "2026-10").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	saved, err := s.SaveTariff(ctx, "msk-water-oct", validTariff(), false)
	if err != nil || saved.Rate != "61.00" || saved.Unit != "м³" {
		t.Fatalf("SaveTariff update = %+v, %v", saved, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRefreshBranch(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT branch_id,resource_id,period FROM monthly_usage WHERE branch_id=\\$1").
		WithArgs("branch-b").
		WillReturnRows(sqlmock.NewRows([]string{"branch_id", "resource_id", "period"}).AddRow("branch-b", "water", "2026-10"))
	mock.ExpectQuery("SELECT meter_id,unit FROM meters WHERE branch_id=\\$1 AND resource_id=\\$2").
		WithArgs("branch-b", "water").
		WillReturnRows(sqlmock.NewRows([]string{"meter_id", "unit"}).AddRow("water-b-01", "м³"))
	mock.ExpectQuery("SELECT t.tariff_id,t.rate::text").
		WithArgs("branch-b", "water", "м³", "2026-09-30", "2026-10-31").
		WillReturnRows(sqlmock.NewRows([]string{"tariff_id", "rate", "valid_from", "valid_until", "source", "consumer_category", "includes_vat"}).
			AddRow("msk-water-oct", "60.48", "2026-10-01", "2027-01-01", "https://mos.ru", "Прочие потребители", false))
	mock.ExpectQuery("SELECT r.reading_date::text,r.value::text,e.kind,e.previous_final::text").
		WithArgs("water-b-01", "2026-09-30", "2026-10-31").
		WillReturnRows(sqlmock.NewRows([]string{"reading_date", "value", "kind", "previous_final"}).
			AddRow("2026-09-30", "1240", nil, nil).
			AddRow("2026-10-31", "1268", nil, nil))
	mock.ExpectExec("INSERT INTO monthly_usage").
		WithArgs("branch-b", "water", "2026-10", "м³", "28", "1693.44", "complete", "complete", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := RefreshBranch(context.Background(), tx, "branch-b"); err != nil {
		t.Fatalf("RefreshBranch = %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
