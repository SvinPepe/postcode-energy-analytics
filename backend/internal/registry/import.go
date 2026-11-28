package registry

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/fastschema/fastschema/db"
	fast "github.com/fastschema/fastschema/fs"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"
)

const archiveData = "postcode_energy_synthetic/data/"

const branchColumns = "branch_id name region_id area_m2 locality type address postal_code floors staff_count timezone heating_type building_year employee_id manager_id photo_path photo_is_placeholder"

type archiveImport struct {
	ctx      context.Context
	tx       db.Client
	archive  fs.FS
	regions  map[string]struct{}
	roles    map[string]struct{}
	branches map[string]struct{}
	users    map[string]string // Empty UUID for an account that was already imported.
}

// ImportArchive loads the registry inside the caller's locked bootstrap transaction.
func ImportArchive(ctx context.Context, tx db.Client, archive fs.FS, password string) error {
	snapshot := archiveImport{
		ctx: ctx, tx: tx, archive: archive,
		regions: make(map[string]struct{}), roles: make(map[string]struct{}),
		branches: make(map[string]struct{}), users: make(map[string]string),
	}
	if err := snapshot.importCatalogs(); err != nil {
		return err
	}

	var branches []archiveRow
	if err := snapshot.read("registry/branches.csv", branchColumns, "postal_code", 1, func(row archiveRow) error {
		id := row.values["branch_id"]
		if id == "branch-a" || id == "branch-b" {
			return fmt.Errorf("reserved demo branch ID %q", id)
		}
		if _, ok := snapshot.regions[row.values["region_id"]]; !ok {
			return fmt.Errorf("unknown region %q", row.values["region_id"])
		}
		if err := row.checkPositiveDecimal("area_m2"); err != nil {
			return err
		}
		branches = append(branches, row)
		snapshot.branches[id] = struct{}{}
		return snapshot.insert("branches", "branch_id name region_id area_m2", 1, row.args("branch_id name region_id area_m2")...)
	}); err != nil {
		return err
	}

	if err := snapshot.importUsers(password); err != nil {
		return err
	}
	if err := snapshot.importAccess(); err != nil {
		return err
	}
	for _, row := range branches {
		if err := snapshot.importBranchDetails(row); err != nil {
			return row.wrap(err)
		}
	}
	return snapshot.importBranchRecords()
}

func archiveRole(role string) string {
	if role == "branch_employee" {
		return "employee"
	}
	return role
}

func (s archiveImport) importCatalogs() error {
	catalogs := []struct {
		file, table, columns string
	}{
		{"regions", "regions", "region_id name climate_proxy timezone"},
		{"branch_types", "branch_types", "type_id name"},
		{"equipment_types", "equipment_types", "equipment_type name"},
		{"resources", "resources", "resource_id name unit unit_label reading_step"},
		{"roles", "registry_roles", "role_id name"},
		{"work_types", "work_types", "work_type name"},
		{"custom_field_definitions", "custom_field_definitions", "field_id label value_type"},
	}
	for _, catalog := range catalogs {
		err := s.read("catalog/"+catalog.file+".csv", catalog.columns, "", 1, func(row archiveRow) error {
			args := row.args(catalog.columns)
			switch catalog.file {
			case "regions":
				s.regions[row.values["region_id"]] = struct{}{}
			case "resources":
				if err := row.checkPositiveDecimal("reading_step"); err != nil {
					return err
				}
				if args[0] == "WATER" {
					args[0] = "water"
				}
				if args[2] == "m3" {
					args[2] = "м³"
				}
			case "roles":
				role := archiveRole(row.values["role_id"])
				switch role {
				case "employee", "branch_manager", "regional_manager", "operations", "admin":
				default:
					return fmt.Errorf("unknown application role %q", role)
				}
				s.roles[role] = struct{}{}
				args[0] = role
			}
			return s.insert(catalog.table, catalog.columns, 1, args...)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s archiveImport) importUsers(password string) error {
	mapped, err := s.tx.Query(s.ctx, "SELECT external_id FROM archive_users")
	if err != nil {
		return err
	}
	existing := make(map[string]struct{}, len(mapped))
	for _, row := range mapped {
		existing[row.GetString("external_id")] = struct{}{}
	}

	return s.read("registry/users.csv", "user_id display_name role region_id branch_id email", "region_id branch_id", 1, func(row archiveRow) error {
		id := row.values["user_id"]
		if !strings.HasPrefix(id, "USR-") {
			return fmt.Errorf("invalid external user ID %q", id)
		}
		role := archiveRole(row.values["role"])
		if _, ok := s.roles[role]; !ok {
			return fmt.Errorf("unknown role %q", row.values["role"])
		}
		region, branch := row.values["region_id"], row.values["branch_id"]
		optionalRegion, optionalBranch := optional(region), optional(branch)
		if _, ok := s.regions[region]; optionalRegion != nil && !ok {
			return fmt.Errorf("unknown region %q", region)
		}
		if _, ok := s.branches[branch]; optionalBranch != nil && !ok {
			return fmt.Errorf("unknown branch %q", branch)
		}
		if _, ok := existing[id]; ok {
			s.users[id] = ""
			return nil
		}

		account := fast.Map{
			"username": id, "email": row.values["email"], "provider": "local",
			"provider_id": id, "active": password != "",
		}
		if password != "" {
			account["password"] = password
		}
		user, err := db.Builder[*fast.User](s.tx).Create(s.ctx, account)
		if err != nil {
			return archiveUserCreateError(id, err)
		}
		userID := user.ID.String()
		if err := s.insert("actors", "user_id role branch_id region_id", 1, userID, role, optionalBranch, optionalRegion); err != nil {
			return err
		}
		if err := s.insert("archive_users", "external_id user_id display_name", 1, id, userID, row.values["display_name"]); err != nil {
			return err
		}
		s.users[id] = userID
		return nil
	})
}

func archiveUserCreateError(id string, err error) error {
	var postgresError *pgconn.PgError
	if errors.As(err, &postgresError) && postgresError.Code == "23505" {
		var field string
		switch postgresError.ConstraintName {
		case "idx_user_username":
			field = "username"
		case "idx_user_email":
			field = "email"
		case "idx_user_provider_provider_id":
			field = "provider/provider_id"
		}
		if field != "" {
			return fmt.Errorf("archive user %q conflicts with an existing FastSchema account on %s", id, field)
		}
	}
	return fmt.Errorf("create FastSchema user %q: %w", id, err)
}

func (s archiveImport) importAccess() error {
	return s.read("registry/user_branch_access.csv", "user_id branch_id", "", 2, func(row archiveRow) error {
		id := row.values["user_id"]
		userID, ok := s.users[id]
		if !ok {
			return fmt.Errorf("unknown archive user %q", id)
		}
		if err := s.checkBranch(row); err != nil {
			return err
		}
		// Restoration of a revoked grant must be an explicit edit.
		if userID == "" {
			return nil
		}
		return s.insert("actor_branch_access", "user_id branch_id", 2, userID, row.values["branch_id"])
	})
}

func (s archiveImport) importBranchDetails(row archiveRow) error {
	for _, col := range []string{"employee_id", "manager_id"} {
		if _, ok := s.users[row.values[col]]; !ok {
			return fmt.Errorf("unknown %s %q", col, row.values[col])
		}
	}
	asset := row.values["photo_path"]
	if path.Dir(asset) != "assets" || path.Ext(asset) != ".svg" {
		return fmt.Errorf("invalid placeholder path %q", asset)
	}
	if info, err := fs.Stat(s.archive, archiveData+asset); err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("missing placeholder asset %q", asset)
	}
	placeholder, err := archiveFlag(row.values["photo_is_placeholder"])
	if err != nil {
		return err
	}
	columns := "branch_id locality type_id address postal_code floors staff_count timezone heating_type building_year employee_id manager_id photo_path photo_is_placeholder"
	args := row.args("branch_id locality type address postal_code floors staff_count timezone heating_type building_year employee_id manager_id photo_path")
	args[4] = optional(row.values["postal_code"])
	return s.insert("branch_details", columns, 1, append(args, placeholder)...)
}

func (s archiveImport) importBranchRecords() error {
	const hours = "branch_id iso_weekday opens_at closes_at"
	if err := s.read("registry/opening_hours.csv", hours, "opens_at closes_at", 2, func(row archiveRow) error {
		if err := s.checkBranch(row); err != nil {
			return err
		}
		return s.insert("opening_hours", hours, 2, row.values["branch_id"], row.values["iso_weekday"],
			optional(row.values["opens_at"]), optional(row.values["closes_at"]))
	}); err != nil {
		return err
	}
	const equipment = "equipment_id branch_id equipment_type label"
	if err := s.read("registry/equipment.csv", equipment+" active", "", 1, func(row archiveRow) error {
		if err := s.checkBranch(row); err != nil {
			return err
		}
		active, err := archiveFlag(row.values["active"])
		if err != nil {
			return err
		}
		return s.insert("equipment", equipment+" active", 1, append(row.args(equipment), active)...)
	}); err != nil {
		return err
	}
	const fields = "branch_id field_id value_type"
	return s.read("registry/custom_field_values.csv", fields+" value", "value", 2, func(row archiveRow) error {
		if err := s.checkBranch(row); err != nil {
			return err
		}
		value, err := customFieldJSON(row.values["value_type"], row.values["value"])
		if err != nil {
			return err
		}
		return s.insert("custom_field_values", fields+" value", 2, append(row.args(fields), value)...)
	})
}

func (s archiveImport) checkBranch(row archiveRow) error {
	id := row.values["branch_id"]
	if _, ok := s.branches[id]; !ok {
		return fmt.Errorf("unknown archive branch %q", id)
	}
	return nil
}

func customFieldJSON(kind, raw string) ([]byte, error) {
	switch kind {
	case "text":
		return json.Marshal(raw)
	case "number":
		if raw == "" {
			return nil, errors.New("missing number")
		}
		return json.Marshal(json.Number(raw))
	case "date":
		if _, err := time.Parse(time.DateOnly, raw); err != nil {
			return nil, err
		}
		return json.Marshal(raw)
	case "boolean":
		value, err := archiveFlag(raw)
		if err != nil {
			return nil, err
		}
		return json.Marshal(value)
	default:
		return nil, fmt.Errorf("unknown custom field type %q", kind)
	}
}

func archiveFlag(value string) (bool, error) {
	switch value {
	case "0":
		return false, nil
	case "1":
		return true, nil
	default:
		return false, fmt.Errorf("expected 0 or 1, got %q", value)
	}
}

func optional(text string) any {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	return text
}

type archiveRow struct {
	file   string
	line   int
	values map[string]string
}

func (r archiveRow) wrap(err error) error {
	return fmt.Errorf("%s:%d: %w", r.file, r.line, err)
}

func (r archiveRow) args(columns string) []any {
	var args []any
	for _, name := range strings.Fields(columns) {
		args = append(args, r.values[name])
	}
	return args
}

func (r archiveRow) checkPositiveDecimal(column string) error {
	value, err := decimal.NewFromString(r.values[column])
	if err != nil || !value.IsPositive() {
		return fmt.Errorf("%s must be a positive decimal", column)
	}
	return nil
}

// Columns and table names are fixed by the importer. All CSV values are SQL parameters.
func (s archiveImport) insert(table, columns string, keyCount int, args ...any) error {
	names := strings.Fields(columns)
	params := make([]string, len(names))
	for i := range params {
		params[i] = fmt.Sprintf("$%d", i+1)
	}
	query := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s) ON CONFLICT (%s) DO NOTHING",
		table, strings.Join(names, ", "), strings.Join(params, ", "), strings.Join(names[:keyCount], ", "))
	_, err := s.tx.Exec(s.ctx, query, args...)
	return err
}

func (s archiveImport) read(file, columns, nullable string, keyCount int, visit func(archiveRow) error) error {
	file = archiveData + file
	f, err := s.archive.Open(file)
	if err != nil {
		return fmt.Errorf("%s:1: %w", file, err)
	}
	defer f.Close()

	input := bufio.NewReader(f)
	const bom = "\uFEFF"
	if prefix, _ := input.Peek(len(bom)); string(prefix) == bom {
		_, _ = input.Discard(len(bom))
	}
	reader := csv.NewReader(input)
	header, err := reader.Read()
	if err != nil {
		return fmt.Errorf("%s:1: %w", file, err)
	}
	index := make(map[string]int, len(header))
	for i, name := range header {
		if _, exists := index[name]; exists {
			return fmt.Errorf("%s:1: duplicate column %q", file, name)
		}
		index[name] = i
	}
	names := strings.Fields(columns)
	for _, name := range names {
		if _, exists := index[name]; !exists {
			return fmt.Errorf("%s:1: missing column %q", file, name)
		}
	}
	optionalColumns := make(map[string]bool)
	for _, name := range strings.Fields(nullable) {
		optionalColumns[name] = true
	}

	seen := make(map[string]struct{})
	for {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		line, _ := reader.FieldPos(0)
		row := archiveRow{file: file, line: line, values: make(map[string]string, len(names))}
		for _, name := range names {
			value := record[index[name]]
			if !utf8.ValidString(value) || strings.ContainsRune(value, 0) || (strings.TrimSpace(value) == "" && !optionalColumns[name]) {
				return row.wrap(fmt.Errorf("invalid value in %q", name))
			}
			row.values[name] = value
		}
		key := row.values[names[0]]
		for _, name := range names[1:keyCount] {
			key += "\x00" + row.values[name]
		}
		if _, exists := seen[key]; exists {
			return row.wrap(fmt.Errorf("duplicate key in %s", strings.Join(names[:keyCount], ", ")))
		}
		seen[key] = struct{}{}
		if err := visit(row); err != nil {
			return row.wrap(err)
		}
	}
	if len(seen) == 0 {
		return fmt.Errorf("%s:1: no records", file)
	}
	return nil
}
