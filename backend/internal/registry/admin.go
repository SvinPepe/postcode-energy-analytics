package registry

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"
)

type AdminRepository interface {
	AdminUsers(context.Context) ([]AdminUser, error)
	SetBranchAccess(ctx context.Context, user string, branches []string) (AdminUser, error)
	AdminBranch(context.Context, string) (AdminBranch, error)
	SaveBranch(ctx context.Context, id string, input BranchInput, create bool) (AdminBranch, error)
	SaveCatalogEntry(ctx context.Context, kind, id string, input CatalogInput, create bool) (Catalog, error)
}

var ErrConflict = errors.New("конфликт при сохранении")

var (
	codePattern    = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]{0,127}$`)
	decimalPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
)

func ValidCode(code string) bool { return codePattern.MatchString(code) }

func positiveDecimal(value string) bool {
	if len(value) > 64 || !decimalPattern.MatchString(value) {
		return false
	}
	parsed, err := decimal.NewFromString(value)
	return err == nil && parsed.IsPositive()
}

// ValidateRegion accepts both catalog regions and the legacy Moscow code used
// by the demo branches and their tariffs.
func ValidateRegion(ctx context.Context, tx *sql.Tx, id string) error {
	if !ValidCode(id) {
		return ErrInvalid
	}
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT $1='77' OR EXISTS (SELECT FROM regions WHERE region_id=$1)
 OR EXISTS (SELECT FROM branches WHERE region_id=$1)`, id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrInvalid
	}
	return nil
}

func adminWriteError(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "23505":
			return fmt.Errorf("%w: такой код уже существует", ErrConflict)
		case "23503", "23514", "22003":
			return ErrInvalid
		}
	}
	return err
}
