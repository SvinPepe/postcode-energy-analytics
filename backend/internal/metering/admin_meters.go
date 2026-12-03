package metering

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"postcode.energy/backend/internal/migrate"
	"postcode.energy/backend/internal/registry"
)

type MeterAdmin interface {
	RegisterMeter(ctx context.Context, branch string, input MeterInput) (RegisteredMeter, error)
}

type MeterInput struct {
	ID         string `json:"meter_id"`
	ResourceID string `json:"resource_id"`
}

type RegisteredMeter struct {
	MeterInput
	Unit string `json:"unit"`
}

// RegisterMeter starts metering a resource without changing an existing meter set.
func (s Store) RegisterMeter(ctx context.Context, branch string, input MeterInput) (RegisteredMeter, error) {
	if !registry.ValidCode(branch) || !registry.ValidCode(input.ID) || !registry.ValidCode(input.ResourceID) {
		return RegisteredMeter{}, ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return RegisteredMeter{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, migrate.WriteLock); err != nil {
		return RegisteredMeter{}, err
	}

	meter := RegisteredMeter{MeterInput: input}
	err = tx.QueryRowContext(ctx, `SELECT unit FROM resources WHERE resource_id=$1`, input.ResourceID).Scan(&meter.Unit)
	if errors.Is(err, sql.ErrNoRows) {
		return RegisteredMeter{}, ErrInvalid
	}
	if err != nil {
		return RegisteredMeter{}, err
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO meters (meter_id,branch_id,resource_id,unit)
 SELECT $1,b.branch_id,$3,$4 FROM branches b WHERE b.branch_id=$2 AND NOT EXISTS (
   SELECT 1 FROM meters m WHERE m.branch_id=b.branch_id AND m.resource_id=$3
 ) ON CONFLICT (meter_id) DO NOTHING RETURNING meter_id`, input.ID, branch, input.ResourceID, meter.Unit).Scan(&meter.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return RegisteredMeter{}, fmt.Errorf("%w: код прибора занят или у объекта уже есть прибор для этого ресурса", registry.ErrConflict)
	}
	if err != nil {
		return RegisteredMeter{}, err
	}
	return meter, tx.Commit()
}
