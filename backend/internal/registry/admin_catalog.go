package registry

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

type CatalogInput struct {
	Name        string `json:"name"`
	Unit        string `json:"unit,omitempty"`
	UnitLabel   string `json:"unit_label,omitempty"`
	ReadingStep string `json:"reading_step,omitempty"`
}

func (s Store) SaveCatalogEntry(ctx context.Context, kind, id string, input CatalogInput, create bool) (Catalog, error) {
	input.Name = strings.TrimSpace(input.Name)
	if !ValidCode(id) || input.Name == "" {
		return Catalog{}, ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Catalog{}, err
	}
	defer tx.Rollback()
	if kind == "resources" {
		err = saveResource(ctx, tx, id, input, create)
	} else {
		err = saveOption(ctx, tx, kind, id, input, create)
	}
	if err != nil {
		return Catalog{}, adminWriteError(err)
	}
	catalog, err := loadCatalog(ctx, tx)
	if err != nil {
		return Catalog{}, err
	}
	return catalog, tx.Commit()
}

func saveOption(ctx context.Context, tx *sql.Tx, kind, id string, input CatalogInput, create bool) error {
	var key string
	switch kind {
	case "branch_types":
		key = "type_id"
	case "equipment_types":
		key = "equipment_type"
	case "work_types":
		key = "work_type"
	default:
		return ErrInvalid
	}
	if input.Unit != "" || input.UnitLabel != "" || input.ReadingStep != "" {
		return ErrInvalid
	}
	if create {
		_, err := tx.ExecContext(ctx, fmt.Sprintf("INSERT INTO %s (%s,name) VALUES ($1,$2)", kind, key), id, input.Name)
		return err
	}
	var updated string
	return tx.QueryRowContext(ctx, fmt.Sprintf("UPDATE %s SET name=$2 WHERE %s=$1 RETURNING %s", kind, key, key),
		id, input.Name).Scan(&updated)
}

func saveResource(ctx context.Context, tx *sql.Tx, id string, input CatalogInput, create bool) error {
	rawUnit := input.Unit
	input.Unit = strings.TrimSpace(input.Unit)
	input.UnitLabel = strings.TrimSpace(input.UnitLabel)
	if input.UnitLabel == "" || !positiveDecimal(input.ReadingStep) || (strings.EqualFold(id, "water") && id != "water") {
		return ErrInvalid
	}
	if create {
		if input.Unit == "m3" {
			input.Unit = "м³"
		}
		if input.Unit == "" {
			return ErrInvalid
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO resources (resource_id,name,unit,unit_label,reading_step)
 VALUES ($1,$2,$3,$4,$5)`, id, input.Name, input.Unit, input.UnitLabel, input.ReadingStep)
		return err
	}
	if rawUnit != "" && input.Unit == "" {
		return ErrInvalid
	}
	var unit string
	if err := tx.QueryRowContext(ctx, `SELECT unit FROM resources WHERE resource_id=$1 FOR UPDATE`, id).Scan(&unit); err != nil {
		return err
	}
	if input.Unit != "" && input.Unit != unit {
		return fmt.Errorf("%w: единица измерения ресурса задаётся при создании", ErrConflict)
	}
	_, err := tx.ExecContext(ctx, `UPDATE resources SET name=$2,unit_label=$3,reading_step=$4 WHERE resource_id=$1`,
		id, input.Name, input.UnitLabel, input.ReadingStep)
	return err
}
