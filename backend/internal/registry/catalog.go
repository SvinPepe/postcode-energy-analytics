package registry

import (
	"context"
	"database/sql"
)

type Option struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type Resource struct {
	ID          string `json:"resource_id"`
	Name        string `json:"name"`
	Unit        string `json:"unit"`
	UnitLabel   string `json:"unit_label"`
	ReadingStep string `json:"reading_step"`
}
type FieldDefinition struct {
	ID        string `json:"field_id"`
	Label     string `json:"label"`
	ValueType string `json:"value_type"`
}

// Catalog lists the reference tables ImportArchive loads, for filters and forms.
type Catalog struct {
	Regions        []Option          `json:"regions"`
	BranchTypes    []Option          `json:"branch_types"`
	Resources      []Resource        `json:"resources"`
	EquipmentTypes []Option          `json:"equipment_types"`
	WorkTypes      []Option          `json:"work_types"`
	CustomFields   []FieldDefinition `json:"custom_fields"`
}

type catalogReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func options(ctx context.Context, db catalogReader, query string) ([]Option, error) {
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Option{}
	for rows.Next() {
		var o Option
		if err := rows.Scan(&o.ID, &o.Name); err != nil {
			return nil, err
		}
		list = append(list, o)
	}
	return list, rows.Err()
}

func (s Store) Catalog(ctx context.Context) (Catalog, error) {
	return loadCatalog(ctx, s.DB)
}

func loadCatalog(ctx context.Context, db catalogReader) (Catalog, error) {
	var c Catalog
	var err error
	for _, q := range []struct {
		into  *[]Option
		query string
	}{
		{&c.Regions, "SELECT region_id,name FROM regions ORDER BY region_id"},
		{&c.BranchTypes, "SELECT type_id,name FROM branch_types ORDER BY type_id"},
		{&c.EquipmentTypes, "SELECT equipment_type,name FROM equipment_types ORDER BY equipment_type"},
		{&c.WorkTypes, "SELECT work_type,name FROM work_types ORDER BY work_type"},
	} {
		if *q.into, err = options(ctx, db, q.query); err != nil {
			return c, err
		}
	}
	rows, err := db.QueryContext(ctx, "SELECT resource_id,name,unit,unit_label,reading_step::text FROM resources ORDER BY resource_id")
	if err != nil {
		return c, err
	}
	defer rows.Close()
	c.Resources = []Resource{}
	for rows.Next() {
		var r Resource
		if err := rows.Scan(&r.ID, &r.Name, &r.Unit, &r.UnitLabel, &r.ReadingStep); err != nil {
			return c, err
		}
		c.Resources = append(c.Resources, r)
	}
	if err := rows.Err(); err != nil {
		return c, err
	}
	fields, err := db.QueryContext(ctx, "SELECT field_id,label,value_type FROM custom_field_definitions ORDER BY field_id")
	if err != nil {
		return c, err
	}
	defer fields.Close()
	c.CustomFields = []FieldDefinition{}
	for fields.Next() {
		var f FieldDefinition
		if err := fields.Scan(&f.ID, &f.Label, &f.ValueType); err != nil {
			return c, err
		}
		c.CustomFields = append(c.CustomFields, f)
	}
	return c, fields.Err()
}
