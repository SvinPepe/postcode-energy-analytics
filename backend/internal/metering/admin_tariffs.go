package metering

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"postcode.energy/backend/internal/migrate"
	"postcode.energy/backend/internal/registry"
)

var ErrTariffConflict = errors.New("конфликт тарифов")
var tariffRate = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

type TariffAdmin interface {
	AdminTariffs(context.Context) ([]AdminTariff, error)
	SaveTariff(ctx context.Context, id string, input TariffInput, create bool) (AdminTariff, error)
}

type TariffInput struct {
	RegionID    string `json:"region_id"`
	ResourceID  string `json:"resource_id"`
	Category    string `json:"consumer_category"`
	IncludesVAT *bool  `json:"includes_vat"`
	From        string `json:"valid_from"`
	Until       string `json:"valid_until"`
	Rate        string `json:"rate_rub_per_unit"`
	Source      string `json:"source"`
}

type AdminTariff struct {
	ID   string `json:"tariff_id"`
	Unit string `json:"unit"`
	TariffInput
}

const adminTariffColumns = `tariff_id,region_id,resource_id,unit,consumer_category,includes_vat,
 valid_from::text,valid_until::text,rate::text,source`

func scanTariff(row interface{ Scan(...any) error }) (AdminTariff, error) {
	var t AdminTariff
	err := row.Scan(&t.ID, &t.RegionID, &t.ResourceID, &t.Unit, &t.Category, &t.IncludesVAT, &t.From, &t.Until, &t.Rate, &t.Source)
	return t, err
}

func (s Store) AdminTariffs(ctx context.Context) ([]AdminTariff, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+adminTariffColumns+` FROM tariffs ORDER BY region_id,resource_id,valid_from,tariff_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tariffs := []AdminTariff{}
	for rows.Next() {
		t, err := scanTariff(rows)
		if err != nil {
			return nil, err
		}
		tariffs = append(tariffs, t)
	}
	return tariffs, rows.Err()
}

func (input TariffInput) valid(id string) bool {
	from, fromErr := time.Parse(time.DateOnly, input.From)
	until, untilErr := time.Parse(time.DateOnly, input.Until)
	return registry.ValidCode(id) && input.Category != "" && input.Source != "" && input.IncludesVAT != nil &&
		fromErr == nil && untilErr == nil && from.Year() > 0 && from.Before(until) &&
		len(input.Rate) <= 64 && tariffRate.MatchString(input.Rate)
}

func (s Store) SaveTariff(ctx context.Context, id string, input TariffInput, create bool) (AdminTariff, error) {
	input.Category = strings.TrimSpace(input.Category)
	input.Source = strings.TrimSpace(input.Source)
	if !input.valid(id) {
		return AdminTariff{}, ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return AdminTariff{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, migrate.WriteLock); err != nil {
		return AdminTariff{}, err
	}
	var affected []AdminTariff
	if !create {
		old, err := scanTariff(tx.QueryRowContext(ctx, `SELECT `+adminTariffColumns+` FROM tariffs WHERE tariff_id=$1 FOR UPDATE`, id))
		if err != nil {
			return AdminTariff{}, err
		}
		affected = append(affected, old)
	}
	if err := registry.ValidateRegion(ctx, tx, input.RegionID); err != nil {
		return AdminTariff{}, err
	}
	var unit string
	if err := tx.QueryRowContext(ctx, `SELECT unit FROM resources WHERE resource_id=$1`, input.ResourceID).Scan(&unit); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return AdminTariff{}, ErrInvalid
		}
		return AdminTariff{}, err
	}
	query := `UPDATE tariffs SET region_id=$2,resource_id=$3,unit=$4,consumer_category=$5,includes_vat=$6,
 valid_from=$7::text::date,valid_until=$8::text::date,rate=$9,source=$10 WHERE tariff_id=$1`
	if create {
		query = `INSERT INTO tariffs (tariff_id,region_id,resource_id,unit,consumer_category,includes_vat,valid_from,valid_until,rate,source)
 VALUES ($1,$2,$3,$4,$5,$6,$7::text::date,$8::text::date,$9,$10)`
	}
	saved, err := scanTariff(tx.QueryRowContext(ctx, query+` RETURNING `+adminTariffColumns,
		id, input.RegionID, input.ResourceID, unit, input.Category, *input.IncludesVAT, input.From, input.Until, input.Rate, input.Source))
	if err != nil {
		return AdminTariff{}, tariffWriteError(err)
	}
	if err := refreshTariffMonths(ctx, tx, append(affected, saved)); err != nil {
		return AdminTariff{}, err
	}
	return saved, tx.Commit()
}

func refreshTariffMonths(ctx context.Context, tx *sql.Tx, tariffs []AdminTariff) error {
	var keys []Key
	for _, t := range tariffs {
		matching, err := monthlyKeys(ctx, tx, `SELECT u.branch_id,u.resource_id,u.period FROM monthly_usage u JOIN branches b USING (branch_id)
 WHERE u.resource_id=$1 AND u.unit=$2 AND b.region_id=$3 AND b.consumer_category=$4 AND b.includes_vat=$5
 AND (u.period || '-01')::date < $7::text::date
 AND (u.period || '-01')::date + interval '1 month' > $6::text::date`,
			t.ResourceID, t.Unit, t.RegionID, t.Category, *t.IncludesVAT, t.From, t.Until)
		if err != nil {
			return err
		}
		keys = append(keys, matching...)
	}
	return refresh(ctx, tx, keys)
}

func tariffWriteError(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "23505":
			return fmt.Errorf("%w: такой код уже существует", ErrTariffConflict)
		case "23P01":
			return fmt.Errorf("%w: период пересекается с действием другого тарифа той же группы", ErrTariffConflict)
		case "23503", "23514", "22003", "22007", "22008":
			return ErrInvalid
		}
	}
	return err
}
