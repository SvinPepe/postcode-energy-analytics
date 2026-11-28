package registry

import (
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"

	"github.com/shopspring/decimal"
)

const branchesCSV = "postcode_energy_synthetic/data/registry/branches.csv"

// ImportBranches inserts archive branches inside the bootstrap transaction.
func ImportBranches(ctx context.Context, tx *sql.Tx, archive fs.FS) error {
	file, err := archive.Open(branchesCSV)
	if err != nil {
		return err
	}
	defer file.Close()

	reader := csv.NewReader(file)
	header, err := reader.Read()
	if err != nil {
		return fmt.Errorf("%s header: %w", branchesCSV, err)
	}
	id := slices.Index(header, "branch_id")
	name := slices.Index(header, "name")
	region := slices.Index(header, "region_id")
	area := slices.Index(header, "area_m2")
	if min(id, name, region, area) < 0 {
		return fmt.Errorf("%s: missing registry column", branchesCSV)
	}

	seen := make(map[string]struct{})
	for {
		row, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("%s: %w", branchesCSV, err)
		}
		line, _ := reader.FieldPos(id)
		value, err := decimal.NewFromString(row[area])
		if row[id] == "" || row[name] == "" || row[region] == "" || err != nil || !value.IsPositive() {
			return fmt.Errorf("%s:%d: invalid branch data", branchesCSV, line)
		}
		if _, duplicate := seen[row[id]]; duplicate {
			return fmt.Errorf("%s:%d: duplicate branch ID %q", branchesCSV, line, row[id])
		}
		seen[row[id]] = struct{}{}
		if _, err = tx.ExecContext(ctx, `INSERT INTO branches (branch_id, name, region_id, area_m2)
			VALUES ($1, $2, $3, $4) ON CONFLICT (branch_id) DO NOTHING`,
			row[id], row[name], row[region], value.String()); err != nil {
			return fmt.Errorf("%s:%d: %w", branchesCSV, line, err)
		}
	}
	if len(seen) == 0 {
		return fmt.Errorf("%s: no branch records", branchesCSV)
	}
	return nil
}
