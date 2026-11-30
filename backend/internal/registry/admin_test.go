package registry

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jackc/pgx/v5/pgconn"
)

type pgxSliceConverter struct{}

func (pgxSliceConverter) ConvertValue(v any) (driver.Value, error) {
	if s, ok := v.([]string); ok {
		return strings.Join(s, ","), nil
	}
	return driver.DefaultParameterConverter.ConvertValue(v)
}

func boolPtr(v bool) *bool    { return &v }
func intPtr(v int) *int       { return &v }
func strPtr(v string) *string { return &v }

func TestAdminHelpers(t *testing.T) {
	for _, valid := range []string{"a", "OPS-47-005", "issue3.test_1"} {
		if !ValidCode(valid) {
			t.Fatalf("ValidCode(%q) = false, want true", valid)
		}
	}
	for _, invalid := range []string{"", ".hidden", "../x", "bad code", strings.Repeat("a", 129)} {
		if ValidCode(invalid) {
			t.Fatalf("ValidCode(%q) = true, want false", invalid)
		}
	}
	for _, pos := range []string{"1", "121.5", "0.001"} {
		if !positiveDecimal(pos) {
			t.Fatalf("positiveDecimal(%q) = false, want true", pos)
		}
	}
	for _, nonPos := range []string{"", "0", "0.0", "-1", "1,5", "abc", strings.Repeat("1", 65)} {
		if positiveDecimal(nonPos) {
			t.Fatalf("positiveDecimal(%q) = true, want false", nonPos)
		}
	}

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT \\$1='77' OR EXISTS").WithArgs("77").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectQuery("SELECT \\$1='77' OR EXISTS").WithArgs("99").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectRollback()

	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	ctx := context.Background()
	if err := ValidateRegion(ctx, tx, "bad region"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid region code = %v, want ErrInvalid", err)
	}
	if err := ValidateRegion(ctx, tx, "77"); err != nil {
		t.Fatalf("region 77 = %v", err)
	}
	if err := ValidateRegion(ctx, tx, "99"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown region = %v, want ErrInvalid", err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAdminUsersAndSetBranchAccess(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.ValueConverterOption(pgxSliceConverter{}))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := Store{DB: db}
	ctx := context.Background()

	const (
		adminID   = "00000000-0000-4000-8000-000000000001"
		archAdmID = "00000000-0000-4000-8000-000000000002"
		empID     = "00000000-0000-4000-8000-000000000003"
		mgrID     = "00000000-0000-4000-8000-000000000004"
	)
	cols := []string{"user_id", "username", "role", "display_name", "active", "region_id", "city_id", "branch_id", "archive_scope", "branch_ids"}

	mock.ExpectQuery("SELECT a.user_id::text, u.username, a.role").
		WillReturnRows(sqlmock.NewRows(cols).
			AddRow(adminID, "admin", "admin", "admin", true, "", "", "", false, `["branch-a","branch-b"]`).
			AddRow(archAdmID, "USR-ADMIN", "admin", "Архивный админ", true, "", "", "", true, `["OPS-47-005"]`))

	users, err := s.AdminUsers(ctx)
	if err != nil || len(users) != 2 || users[0].AccessEditable || !users[1].AccessEditable {
		t.Fatalf("AdminUsers = %+v, %v", users, err)
	}

	if _, err := s.SetBranchAccess(ctx, "not-a-uuid", []string{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad uuid = %v, want ErrInvalid", err)
	}
	if _, err := s.SetBranchAccess(ctx, empID, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil branches = %v, want ErrInvalid", err)
	}
	if _, err := s.SetBranchAccess(ctx, empID, []string{"bad branch"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad branch code = %v, want ErrInvalid", err)
	}

	// System admin access cannot be overridden.
	mock.ExpectBegin()
	mock.ExpectExec("SELECT pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT a.user_id::text, u.username, a.role").
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows(cols).AddRow(adminID, "admin", "admin", "admin", true, "", "", "", false, `["branch-a"]`))
	mock.ExpectRollback()
	if _, err := s.SetBranchAccess(ctx, adminID, []string{}); !errors.Is(err, ErrConflict) {
		t.Fatalf("admin access edit = %v, want ErrConflict", err)
	}

	// Regional manager cannot be granted a branch outside their region.
	mock.ExpectBegin()
	mock.ExpectExec("SELECT pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT a.user_id::text, u.username, a.role").
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows(cols).AddRow(mgrID, "manager", "regional_manager", "manager", true, "77", "", "", false, `["branch-a"]`))
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM branches").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectRollback()
	if _, err := s.SetBranchAccess(ctx, mgrID, []string{"OPS-47-005"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("cross-region manager grant = %v, want ErrInvalid", err)
	}

	// Empty list revokes all access and persists override flag.
	mock.ExpectBegin()
	mock.ExpectExec("SELECT pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT a.user_id::text, u.username, a.role").
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows(cols).AddRow(empID, "employee", "employee", "employee", true, "", "", "branch-b", false, `["branch-b"]`))
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM branches").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec("DELETE FROM actor_branch_access WHERE user_id=\\$1").WithArgs(sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("INSERT INTO actor_branch_access").WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("UPDATE actors SET branch_access_overridden=true WHERE user_id=\\$1").WithArgs(sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT a.user_id::text, u.username, a.role").
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows(cols).AddRow(empID, "employee", "employee", "employee", true, "", "", "branch-b", false, `[]`))
	mock.ExpectCommit()

	updated, err := s.SetBranchAccess(ctx, empID, []string{})
	if err != nil || len(updated.BranchIDs) != 0 || !updated.AccessEditable {
		t.Fatalf("revoke SetBranchAccess = %+v, %v", updated, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBranchInputValidationAndSaveBranch(t *testing.T) {
	validInput := func() BranchInput {
		return BranchInput{
			Name:             "Проверочное отделение",
			RegionID:         "77",
			Area:             "121.5",
			TypeID:           "urban",
			Floors:           intPtr(2),
			ConsumerCategory: "Прочие потребители",
			IncludesVAT:      boolPtr(false),
			OpeningHours: []OpeningHour{
				{Weekday: 1, OpensAt: strPtr("09:00"), ClosesAt: strPtr("24:00")},
				{Weekday: 7, OpensAt: nil, ClosesAt: nil},
			},
			Equipment: []EquipmentInput{
				{ID: "eq-1", TypeID: "led", Label: "Освещение", Active: boolPtr(true)},
			},
		}
	}

	if err := validInput().validate("issue3-test"); err != nil {
		t.Fatalf("valid input rejected: %v", err)
	}
	badCases := []struct {
		name  string
		id    string
		alter func(*BranchInput)
	}{
		{"bad id", "bad id", func(*BranchInput) {}},
		{"empty name", "b1", func(b *BranchInput) { b.Name = "" }},
		{"bad type_id", "b1", func(b *BranchInput) { b.TypeID = "bad type" }},
		{"zero area", "b1", func(b *BranchInput) { b.Area = "0" }},
		{"zero floors", "b1", func(b *BranchInput) { b.Floors = intPtr(0) }},
		{"nil vat", "b1", func(b *BranchInput) { b.IncludesVAT = nil }},
		{"duplicate weekday", "b1", func(b *BranchInput) {
			b.OpeningHours = append(b.OpeningHours, OpeningHour{Weekday: 1, OpensAt: nil, ClosesAt: nil})
		}},
		{"reversed hours", "b1", func(b *BranchInput) {
			b.OpeningHours = []OpeningHour{{Weekday: 1, OpensAt: strPtr("18:00"), ClosesAt: strPtr("09:00")}}
		}},
		{"opens_at 24:00", "b1", func(b *BranchInput) {
			b.OpeningHours = []OpeningHour{{Weekday: 1, OpensAt: strPtr("24:00"), ClosesAt: strPtr("24:00")}}
		}},
		{"half null hours", "b1", func(b *BranchInput) {
			b.OpeningHours = []OpeningHour{{Weekday: 1, OpensAt: strPtr("09:00"), ClosesAt: nil}}
		}},
		{"bad equipment type", "b1", func(b *BranchInput) { b.Equipment[0].TypeID = "bad type" }},
		{"duplicate equipment", "b1", func(b *BranchInput) { b.Equipment = append(b.Equipment, b.Equipment[0]) }},
		{"empty equipment label", "b1", func(b *BranchInput) { b.Equipment[0].Label = "   " }},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			in := validInput()
			tc.alter(&in)
			if err := in.validate(tc.id); !errors.Is(err, ErrInvalid) {
				t.Fatalf("%s = %v, want ErrInvalid", tc.name, err)
			}
		})
	}

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	branchCols := []string{
		"branch_id", "name", "region_id", "area_m2", "region_name", "type_id", "type_name",
		"address", "floors", "employee_name", "manager_name", "consumer_category", "includes_vat", "employee_id", "manager_id",
	}

	// Update changing VAT requires RefreshBranch and runs it inside the same tx.
	refreshed := false
	s := Store{
		DB: db,
		RefreshBranch: func(_ context.Context, _ *sql.Tx, branch string) error {
			if branch != "branch-b" {
				t.Fatalf("unexpected RefreshBranch arg: %s", branch)
			}
			refreshed = true
			return nil
		},
	}

	in := validInput()
	in.OpeningHours = nil
	in.Equipment = nil
	in.IncludesVAT = boolPtr(true)

	mock.ExpectBegin()
	mock.ExpectExec("SELECT pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT region_id,consumer_category,includes_vat FROM branches").
		WithArgs("branch-b").
		WillReturnRows(sqlmock.NewRows([]string{"region_id", "consumer_category", "includes_vat"}).AddRow("77", "Прочие потребители", false))
	mock.ExpectQuery("SELECT \\$1='77' OR EXISTS").WithArgs("77").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectExec("UPDATE branches SET name=\\$2").
		WithArgs("branch-b", "Проверочное отделение", "77", "121.5", "Прочие потребители", true).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO branch_details").
		WithArgs("branch-b", "urban", "", intPtr(2), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectQuery("SELECT b.branch_id,b.name,b.region_id,b.area_m2::text").
		WithArgs("branch-b").
		WillReturnRows(sqlmock.NewRows(branchCols).AddRow(
			"branch-b", "Проверочное отделение", "77", "121.5", "", "urban", "Городское",
			"", 2, "", "", "Прочие потребители", true, nil, nil,
		))
	mock.ExpectQuery("SELECT iso_weekday,left\\(opens_at::text,5\\),left\\(closes_at::text,5\\) FROM opening_hours").
		WithArgs("branch-b").
		WillReturnRows(sqlmock.NewRows([]string{"iso_weekday", "opens_at", "closes_at"}))
	mock.ExpectQuery("SELECT e.equipment_id,e.equipment_type,t.name,e.label,e.active FROM equipment").
		WithArgs("branch-b").
		WillReturnRows(sqlmock.NewRows([]string{"equipment_id", "equipment_type", "name", "label", "active"}))
	mock.ExpectCommit()

	saved, err := s.SaveBranch(ctx, "branch-b", in, false)
	if err != nil || !refreshed || !*saved.IncludesVAT {
		t.Fatalf("SaveBranch update = %+v, refreshed=%v, err=%v", saved, refreshed, err)
	}

	// Cross-branch equipment conflict returns ErrConflict and rolls back.
	inWithEq := validInput()
	inWithEq.OpeningHours = nil
	mock.ExpectBegin()
	mock.ExpectExec("SELECT pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT \\$1='77' OR EXISTS").WithArgs("77").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectExec("INSERT INTO branches").
		WithArgs("new-ops", "Проверочное отделение", "77", "121.5", "Прочие потребители", false).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("INSERT INTO branch_details").
		WithArgs("new-ops", "urban", "", intPtr(2), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectQuery("INSERT INTO equipment").
		WithArgs("eq-1", "new-ops", "led", "Освещение", true).
		WillReturnError(sql.ErrNoRows)
	mock.ExpectRollback()

	if _, err := s.SaveBranch(ctx, "new-ops", inWithEq, true); !errors.Is(err, ErrConflict) {
		t.Fatalf("equipment conflict = %v, want ErrConflict", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSaveCatalogEntry(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := Store{DB: db}
	ctx := context.Background()

	// Validation errors inside tx.
	mock.ExpectBegin()
	mock.ExpectRollback()
	if _, err := s.SaveCatalogEntry(ctx, "resources", "WATER", CatalogInput{Name: "Вода", Unit: "м³", UnitLabel: "м³", ReadingStep: "1"}, true); !errors.Is(err, ErrInvalid) {
		t.Fatalf("WATER duplicate = %v, want ErrInvalid", err)
	}
	mock.ExpectBegin()
	mock.ExpectRollback()
	if _, err := s.SaveCatalogEntry(ctx, "unknown_kind", "k1", CatalogInput{Name: "Тест"}, true); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown kind = %v, want ErrInvalid", err)
	}
	mock.ExpectBegin()
	mock.ExpectRollback()
	if _, err := s.SaveCatalogEntry(ctx, "branch_types", "k1", CatalogInput{Name: "Тип", Unit: "шт"}, true); !errors.Is(err, ErrInvalid) {
		t.Fatalf("option with unit = %v, want ErrInvalid", err)
	}
	mock.ExpectBegin()
	mock.ExpectRollback()
	if _, err := s.SaveCatalogEntry(ctx, "resources", "water", CatalogInput{Name: "Вода", Unit: "   ", UnitLabel: "м³", ReadingStep: "0.1"}, false); !errors.Is(err, ErrInvalid) {
		t.Fatalf("whitespace unit on update = %v, want ErrInvalid", err)
	}

	// Update resource changing unit returns ErrConflict.
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT unit FROM resources WHERE resource_id=\\$1 FOR UPDATE").
		WithArgs("water").
		WillReturnRows(sqlmock.NewRows([]string{"unit"}).AddRow("м³"))
	mock.ExpectRollback()
	if _, err := s.SaveCatalogEntry(ctx, "resources", "water", CatalogInput{Name: "Вода", Unit: "л", UnitLabel: "л", ReadingStep: "1"}, false); !errors.Is(err, ErrConflict) {
		t.Fatalf("unit change = %v, want ErrConflict", err)
	}

	// Duplicate ID maps PG 23505 to ErrConflict.
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO branch_types").
		WithArgs("urban", "Городское").
		WillReturnError(&pgconn.PgError{Code: "23505"})
	mock.ExpectRollback()
	if _, err := s.SaveCatalogEntry(ctx, "branch_types", "urban", CatalogInput{Name: "Городское"}, true); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate branch_type = %v, want ErrConflict", err)
	}

	// Create resource normalizes m3 -> м³ and returns reloaded catalog.
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO resources").
		WithArgs("steam", "Пар", "м³", "м³", "0.1").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectQuery("SELECT region_id,name FROM regions").WillReturnRows(sqlmock.NewRows([]string{"region_id", "name"}))
	mock.ExpectQuery("SELECT type_id,name FROM branch_types").WillReturnRows(sqlmock.NewRows([]string{"type_id", "name"}))
	mock.ExpectQuery("SELECT equipment_type,name FROM equipment_types").WillReturnRows(sqlmock.NewRows([]string{"equipment_type", "name"}))
	mock.ExpectQuery("SELECT work_type,name FROM work_types").WillReturnRows(sqlmock.NewRows([]string{"work_type", "name"}))
	mock.ExpectQuery("SELECT resource_id,name,unit,unit_label,reading_step::text FROM resources").
		WillReturnRows(sqlmock.NewRows([]string{"resource_id", "name", "unit", "unit_label", "reading_step"}).
			AddRow("steam", "Пар", "м³", "м³", "0.1"))
	mock.ExpectQuery("SELECT field_id,label,value_type FROM custom_field_definitions").
		WillReturnRows(sqlmock.NewRows([]string{"field_id", "label", "value_type"}))
	mock.ExpectCommit()

	catalog, err := s.SaveCatalogEntry(ctx, "resources", "steam", CatalogInput{
		Name: "Пар", Unit: "m3", UnitLabel: "м³", ReadingStep: "0.1",
	}, true)
	if err != nil || len(catalog.Resources) != 1 || catalog.Resources[0].Unit != "м³" {
		t.Fatalf("create resource = %+v, %v", catalog, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
