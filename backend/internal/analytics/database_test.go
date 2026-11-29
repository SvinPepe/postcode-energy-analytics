package analytics

import (
	"context"
	"database/sql/driver"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"postcode.energy/backend/internal/metering"
)

// sqlmock's default converter cannot represent pgx's []string array argument.
type arrayConverter struct{}

func (arrayConverter) ConvertValue(value any) (driver.Value, error) {
	if ids, ok := value.([]string); ok {
		return strings.Join(ids, ","), nil
	}
	return driver.DefaultParameterConverter.ConvertValue(value)
}

type monthlyStub struct {
	history []metering.MonthlyUsage
	months  map[string][]metering.MonthlyUsage
	err     error
	from    string
	to      string
}

func (s *monthlyStub) History(_ context.Context, _, _, from, to string) ([]metering.MonthlyUsage, error) {
	s.from, s.to = from, to
	return s.history, s.err
}

func (s *monthlyStub) Usage(_ context.Context, _ []string, _, period string) ([]metering.MonthlyUsage, error) {
	return s.months[period], s.err
}

func month(branch, period, resource, unit, quantity string) metering.MonthlyUsage {
	return metering.MonthlyUsage{
		Key:  metering.Key{BranchID: branch, ResourceID: resource, Period: period},
		Unit: unit, Quantity: ptr(quantity), Coverage: "complete",
	}
}

func TestDatabaseComparison(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.ValueConverterOption(arrayConverter{}))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT b.region_id").WithArgs("branch-b").
		WillReturnRows(sqlmock.NewRows([]string{"region", "area", "type", "heating"}).AddRow("77", "150", "urban", "district_heat"))
	mock.ExpectQuery("SELECT b.branch_id").WithArgs("77", "urban", "branch-b,peer-1,peer-2,peer-3", "branch-b", "").
		WillReturnRows(sqlmock.NewRows([]string{"branch_id", "area"}).AddRow("peer-1", "75").AddRow("peer-2", "150").AddRow("peer-3", "300"))
	data := &monthlyStub{
		history: []metering.MonthlyUsage{
			month("branch-b", "2026-07", "water", "м³", "19"),
			month("branch-b", "2026-08", "water", "м³", "21"),
			month("branch-b", "2026-09", "water", "м³", "20"),
			month("branch-b", "2026-10", "water", "м³", "999"), // Current and future months never enter the baseline.
			month("branch-b", "2026-11", "water", "м³", "999"),
		},
		months: map[string][]metering.MonthlyUsage{
			"2026-09": {month("peer-1", "2026-09", "water", "м³", "9"), month("peer-2", "2026-09", "water", "м³", "19"), month("peer-3", "2026-09", "water", "м³", "36")},
			"2026-10": {month("peer-1", "2026-10", "water", "м³", "11"), month("peer-2", "2026-10", "water", "м³", "23"), month("peer-3", "2026-10", "water", "м³", "48")},
		},
	}
	ctx := WithBranches(context.Background(), []string{"branch-b", "peer-1", "peer-2", "peer-3"})
	current := metering.Calculation{Key: metering.Key{BranchID: "branch-b", ResourceID: "water", Period: "2026-10"}, Unit: "м³"}
	got, err := (Database{DB: db, Usage: data}).Compare(ctx, current)
	if err != nil {
		t.Fatal(err)
	}
	if data.from != "2026-04" || data.to != "2026-09" || !reflect.DeepEqual(got.History, []string{"19", "21", "20"}) || got.MinHistory != 3 {
		t.Fatalf("history: %+v, range %s..%s", got, data.from, data.to)
	}
	if !reflect.DeepEqual(got.PreviousPeers, []string{"18", "19", "18"}) || !reflect.DeepEqual(got.CurrentPeers, []string{"22", "23", "24"}) || got.HistoryReason != "" || got.PeerReason != "" {
		t.Fatalf("area-normalized peers: %+v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestDatabaseSeasonalHistory(t *testing.T) {
	for _, resource := range []string{"HEAT", "GAS", "EL"} {
		t.Run(resource, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			mock.ExpectQuery("SELECT b.region_id").WithArgs("b").
				WillReturnRows(sqlmock.NewRows([]string{"region", "area", "type", "heating"}).AddRow("47", "150", "district", "electric"))
			data := &monthlyStub{history: []metering.MonthlyUsage{
				month("b", "2024-10", resource, "unit", "10"),
				month("b", "2025-10", resource, "unit", "12"),
				month("b", "2026-07", resource, "unit", "0"),
				month("b", "2026-08", resource, "unit", "0"),
				month("b", "2026-09", resource, "unit", "1"),
			}}
			current := metering.Calculation{Key: metering.Key{BranchID: "b", ResourceID: resource, Period: "2026-10"}, Unit: "unit"}
			got, err := (Database{DB: db, Usage: data}).Compare(context.Background(), current)
			if err != nil || got.MinHistory != 2 || !reflect.DeepEqual(got.History, []string{"10", "12"}) || data.from != "2024-10" || *got.PreviousQuantity != "1" || got.PeerReason == "" {
				t.Fatalf("seasonal history: %+v, %v", got, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDatabaseRequiresSamePeersInBothMonths(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.ValueConverterOption(arrayConverter{}))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT b.region_id").WithArgs("b").
		WillReturnRows(sqlmock.NewRows([]string{"region", "area", "type", "heating"}).AddRow("47", "150", "district", "district_heat"))
	mock.ExpectQuery("SELECT b.branch_id").WithArgs("47", "district", "b,p1,p2,p3,p4,p5", "b", "").
		WillReturnRows(sqlmock.NewRows([]string{"id", "area"}).AddRow("p1", "150").AddRow("p2", "150").AddRow("p3", "150").AddRow("p4", "150").AddRow("p5", "150"))
	data := &monthlyStub{
		history: []metering.MonthlyUsage{month("b", "2026-09", "water", "м³", "10")},
		months: map[string][]metering.MonthlyUsage{
			"2026-09": {month("p1", "2026-09", "water", "м³", "1"), month("p2", "2026-09", "water", "м³", "2"), month("p3", "2026-09", "water", "м³", "3")},
			"2026-10": {month("p3", "2026-10", "water", "м³", "3"), month("p4", "2026-10", "water", "м³", "4"), month("p5", "2026-10", "water", "м³", "5")},
		},
	}
	ctx := WithBranches(context.Background(), []string{"b", "p1", "p2", "p3", "p4", "p5"})
	got, err := (Database{DB: db, Usage: data}).Compare(ctx, metering.Calculation{Key: metering.Key{BranchID: "b", ResourceID: "water", Period: "2026-10"}, Unit: "м³"})
	if err != nil || len(got.CurrentPeers) != 1 || !strings.Contains(got.PeerReason, "доступно 1") || !strings.Contains(got.PeerReason, "Группа не расширялась") {
		t.Fatalf("changing peers must not meet quorum: %+v, %v", got, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestDatabaseHistoryQuality(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT b.region_id").WillReturnRows(sqlmock.NewRows([]string{"region", "area", "type", "heating"}).AddRow("77", "150", "", ""))
	missing := month("b", "2026-07", "water", "м³", "100")
	missing.Coverage = "missing_reading"
	noCost := month("b", "2026-08", "water", "м³", "5")
	noCost.CostStatus = "missing_tariff"
	data := &monthlyStub{history: []metering.MonthlyUsage{
		month("b", "2026-04", "water", "м³", "0"), // A measured zero is usable.
		missing, noCost,
		month("b", "2026-09", "water", "m3", "99"), // Incompatible unit.
		month("b", "2026-06", "water", "м³", "-1"),
	}}
	got, err := (Database{DB: db, Usage: data}).Compare(context.Background(), metering.Calculation{Key: metering.Key{BranchID: "b", ResourceID: "water", Period: "2026-10"}, Unit: "м³"})
	if err != nil || !reflect.DeepEqual(got.History, []string{"0", "5"}) || got.HistoryReason == "" || !strings.Contains(got.PeerReason, "не указан тип") {
		t.Fatalf("quality handling: %+v, %v", got, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestDatabasePropagatesHistoryFailure(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT b.region_id").WillReturnRows(sqlmock.NewRows([]string{"region", "area", "type", "heating"}).AddRow("77", "150", "urban", "district_heat"))
	failure := errors.New("database unavailable")
	_, err = (Database{DB: db, Usage: &monthlyStub{err: failure}}).Compare(context.Background(), metering.Calculation{Key: metering.Key{BranchID: "b", ResourceID: "water", Period: "2026-10"}})
	if !errors.Is(err, failure) {
		t.Fatalf("a read failure must not become insufficient_data: %v", err)
	}
}
