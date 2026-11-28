package registry

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestCatalogReadsArchiveTables(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	option := func(query, id, name string) {
		mock.ExpectQuery(query).WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(id, name))
	}
	option("SELECT region_id,name FROM regions", "47", "Ленинградская область")
	option("SELECT type_id,name FROM branch_types", "urban", "Городское")
	option("SELECT equipment_type,name FROM equipment_types", "led", "Освещение")
	option("SELECT work_type,name FROM work_types", "repair", "Ремонт")
	mock.ExpectQuery("SELECT resource_id,name,unit,unit_label,reading_step::text FROM resources").
		WillReturnRows(sqlmock.NewRows([]string{"resource_id", "name", "unit", "unit_label", "reading_step"}).
			AddRow("water", "Холодная вода", "м³", "м³", "0.001"))
	mock.ExpectQuery("SELECT field_id,label,value_type FROM custom_field_definitions").
		WillReturnRows(sqlmock.NewRows([]string{"field_id", "label", "value_type"}).AddRow("has_air_curtain", "Тепловая завеса", "boolean"))

	c, err := Store{DB: db}.Catalog(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if c.Regions[0].ID != "47" || c.WorkTypes[0].Name != "Ремонт" || c.Resources[0].Unit != "м³" || c.Resources[0].ReadingStep != "0.001" || c.CustomFields[0].ValueType != "boolean" {
		t.Fatalf("Catalog = %+v", c)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
