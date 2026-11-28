package registry

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/fastschema/fastschema/db"
	"github.com/fastschema/fastschema/entity"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestArchiveCustomFieldJSON(t *testing.T) {
	tests := []struct {
		name, kind, raw, want string
	}{
		{"text keeps whitespace", "text", " \tтекст ", "\" \\tтекст \""},
		{"empty text", "text", "", "\"\""},
		{"decimal", "number", "-12.50", "-12.50"},
		{"empty number", "number", "", ""},
		{"invalid number", "number", "NaN", ""},
		{"date", "date", "2024-02-29", "\"2024-02-29\""},
		{"invalid date", "date", "2026-02-29", ""},
		{"true", "boolean", "1", "true"},
		{"false", "boolean", "0", "false"},
		{"invalid flag", "boolean", "true", ""},
		{"unknown type", "unsupported", "text", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := customFieldJSON(tt.kind, tt.raw)
			if tt.want == "" {
				if err == nil {
					t.Fatalf("customFieldJSON(%q, %q) accepted invalid input", tt.kind, tt.raw)
				}
				return
			}
			if err != nil || string(got) != tt.want {
				t.Fatalf("customFieldJSON(%q, %q) = %q, %v, want %q", tt.kind, tt.raw, got, err, tt.want)
			}
		})
	}
}

func TestArchiveFlag(t *testing.T) {
	for _, tt := range []struct {
		input string
		want  bool
		valid bool
	}{
		{"0", false, true},
		{"1", true, true},
		{"", false, false},
		{" 1", false, false},
		{"2", false, false},
	} {
		got, err := archiveFlag(tt.input)
		if got != tt.want || (err == nil) != tt.valid {
			t.Errorf("archiveFlag(%q) = %v, %v, want value %v and valid=%v", tt.input, got, err, tt.want, tt.valid)
		}
	}
}

func TestArchiveRole(t *testing.T) {
	for _, role := range []string{"branch_manager", "regional_manager", "operations", "admin"} {
		if got := archiveRole(role); got != role {
			t.Errorf("archiveRole(%q) = %q", role, got)
		}
	}
	if got := archiveRole("branch_employee"); got != "employee" {
		t.Errorf("archiveRole(branch_employee) = %q", got)
	}
}

func TestArchiveReadCSV(t *testing.T) {
	const file = "registry/test.csv"
	for _, tt := range []struct {
		name, csv, wantError string
	}{
		{"BOM", "\uFEFFid,value\nMiXeD,  текст  \n", ""},
		{"BOM before quoted header", "\uFEFF\"id\",value\r\nMiXeD,\"  текст  \"\r\n", ""},
		{"duplicate column", "id,id\nMiXeD,a\n", ":1: duplicate column"},
		{"missing column", "wrong,value\nMiXeD,a\n", ":1: missing column"},
		{"malformed row", "id,value\nMiXeD\n", "line 2"},
		{"empty required value", "id,value\n   ,a\n", ":2: invalid value in \"id\""},
		{"invalid UTF-8", "id,value\nMiXeD,\xff\n", ":2: invalid value in \"value\""},
		{"duplicate key", "id,value\nMiXeD,a\nMiXeD,b\n", ":3: duplicate key"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			snapshot := archiveImport{archive: fstest.MapFS{archiveData + file: {Data: []byte(tt.csv)}}}
			var rows []archiveRow
			err := snapshot.read(file, "id value", "value", 1, func(row archiveRow) error {
				rows = append(rows, row)
				return nil
			})
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), file) || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf("read error = %v, want %s and %q", err, file, tt.wantError)
				}
				return
			}
			want := []archiveRow{{file: archiveData + file, line: 2, values: map[string]string{"id": "MiXeD", "value": "  текст  "}}}
			if err != nil || !reflect.DeepEqual(rows, want) {
				t.Fatalf("read = %+v, %v, want %+v", rows, err, want)
			}
		})
	}
}

const archiveTestID = "USR-MiXeD"
const archiveTestBranch = "OPS-MiXeD"

func TestImportArchiveWithExistingMapping(t *testing.T) {
	archive := testRegistryArchive(archiveTestBranch, "assets/facade.svg")
	tx := &archiveImportDB{
		mapped:  []*entity.Entity{entity.New().Set("external_id", archiveTestID)},
		inserts: make(map[string][][]any),
	}
	if err := ImportArchive(context.Background(), tx, archive, "test-password"); err != nil {
		t.Fatal(err)
	}
	if len(tx.inserts["actors"])+len(tx.inserts["archive_users"])+len(tx.inserts["actor_branch_access"]) != 0 {
		t.Fatal("repeat import modified an existing account or recreated an absent grant")
	}
	want := map[string][][]any{
		"resources":           {{"water", "Вода", "м³", "м³", "0.01"}, {"GAS", "Газ", "м³", "м³", "0.01"}},
		"registry_roles":      {{"employee", "Сотрудник"}},
		"branches":            {{archiveTestBranch, "Отделение", "77", "30"}},
		"branch_details":      {{archiveTestBranch, "Москва", "urban", "Улица", nil, "1", "2", "Europe/Moscow", "gas", "2020", archiveTestID, archiveTestID, "assets/facade.svg", true}},
		"opening_hours":       {{archiveTestBranch, "1", nil, nil}},
		"equipment":           {{"Eq-MiXeD", archiveTestBranch, "boiler", "Котёл", true}},
		"custom_field_values": {{archiveTestBranch, "note", "text", []byte("\"  текст  \"")}},
	}
	for table, expected := range want {
		if got := tx.inserts[table]; !reflect.DeepEqual(got, expected) {
			t.Errorf("inserts for %s = %#v, want %#v", table, got, expected)
		}
	}
}

func TestImportArchiveRejectsInvalidBranch(t *testing.T) {
	for _, tt := range []struct {
		name, branch, asset, want string
	}{
		{"reserved A", "branch-a", "assets/facade.svg", "reserved demo branch ID"},
		{"reserved B", "branch-b", "assets/facade.svg", "reserved demo branch ID"},
		{"outside assets", archiveTestBranch, "other/facade.svg", "invalid placeholder path"},
		{"wrong extension", archiveTestBranch, "assets/facade.png", "invalid placeholder path"},
		{"missing asset", archiveTestBranch, "assets/absent.svg", "missing placeholder asset"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			archive := testRegistryArchive(tt.branch, tt.asset)
			tx := &archiveImportDB{
				mapped:  []*entity.Entity{entity.New().Set("external_id", archiveTestID)},
				inserts: make(map[string][][]any),
			}
			err := ImportArchive(context.Background(), tx, archive, "")
			if err == nil || !strings.Contains(err.Error(), "registry/branches.csv:2: "+tt.want) {
				t.Fatalf("ImportArchive error = %v, want branches.csv:2 and %q", err, tt.want)
			}
			if len(tx.inserts["branch_details"]) != 0 {
				t.Fatal("invalid branch details were inserted")
			}
		})
	}
}

func TestImportArchiveAccountConflict(t *testing.T) {
	for _, tt := range []struct {
		index, field string
	}{
		{"idx_user_username", "username"},
		{"idx_user_email", "email"},
		{"idx_user_provider_provider_id", "provider/provider_id"},
	} {
		t.Run(tt.field, func(t *testing.T) {
			const duplicateValue = "existing-account-private-data"
			tx := &archiveImportDB{
				inserts: make(map[string][][]any),
				createErr: fmt.Errorf("create user: %w", &pgconn.PgError{
					Code: "23505", ConstraintName: tt.index, Message: duplicateValue,
				}),
			}
			err := ImportArchive(context.Background(), tx, testRegistryArchive(archiveTestBranch, "assets/facade.svg"), "")
			want := archiveData + "registry/users.csv:2: archive user \"USR-MiXeD\" conflicts with an existing FastSchema account on " + tt.field
			if err == nil || err.Error() != want {
				t.Fatalf("ImportArchive error = %v, want %q", err, want)
			}
			if len(tx.inserts["actors"])+len(tx.inserts["archive_users"])+len(tx.inserts["actor_branch_access"]) != 0 {
				t.Fatal("import granted access to an existing FastSchema account")
			}
		})
	}
}

func testRegistryArchive(branch, asset string) fstest.MapFS {
	return fstest.MapFS{
		archiveData + "catalog/regions.csv":                  {Data: []byte("region_id,name,climate_proxy,timezone\n77,Москва,Москва,Europe/Moscow\n")},
		archiveData + "catalog/branch_types.csv":             {Data: []byte("type_id,name\nurban,Городское\n")},
		archiveData + "catalog/equipment_types.csv":          {Data: []byte("equipment_type,name\nboiler,Котёл\n")},
		archiveData + "catalog/resources.csv":                {Data: []byte("resource_id,name,unit,unit_label,reading_step\nWATER,Вода,m3,м³,0.01\nGAS,Газ,m3,м³,0.01\n")},
		archiveData + "catalog/roles.csv":                    {Data: []byte("role_id,name\nbranch_employee,Сотрудник\n")},
		archiveData + "catalog/work_types.csv":               {Data: []byte("work_type,name\ncheck,Проверка\n")},
		archiveData + "catalog/custom_field_definitions.csv": {Data: []byte("field_id,label,value_type\nnote,Заметка,text\n")},
		archiveData + "registry/branches.csv":                {Data: []byte(strings.ReplaceAll(branchColumns, " ", ",") + "\n" + branch + ",Отделение,77,30,Москва,urban,Улица,  ,1,2,Europe/Moscow,gas,2020," + archiveTestID + "," + archiveTestID + "," + asset + ",1\n")},
		archiveData + "registry/users.csv":                   {Data: []byte("user_id,display_name,role,region_id,branch_id,email\n" + archiveTestID + ",Сотрудник,branch_employee,  ,\t ,test@example.invalid\n")},
		archiveData + "registry/user_branch_access.csv":      {Data: []byte("user_id,branch_id\n" + archiveTestID + "," + branch + "\n")},
		archiveData + "registry/opening_hours.csv":           {Data: []byte("branch_id,iso_weekday,opens_at,closes_at\n" + branch + ",1,  ,\t \n")},
		archiveData + "registry/equipment.csv":               {Data: []byte("equipment_id,branch_id,equipment_type,label,active\nEq-MiXeD," + branch + ",boiler,Котёл,1\n")},
		archiveData + "registry/custom_field_values.csv":     {Data: []byte("branch_id,field_id,value_type,value\n" + branch + ",note,text,  текст  \n")},
		archiveData + "assets/facade.svg":                    {Data: []byte("<svg/>")},
	}
}

type archiveImportDB struct {
	db.Client
	mapped    []*entity.Entity
	createErr error
	inserts   map[string][][]any
}

func (m *archiveImportDB) Query(_ context.Context, query string, _ ...any) ([]*entity.Entity, error) {
	if query != "SELECT external_id FROM archive_users" {
		return nil, fmt.Errorf("unexpected query: %s", query)
	}
	return m.mapped, nil
}

func (m *archiveImportDB) Exec(_ context.Context, query string, args ...any) (sql.Result, error) {
	insert, ok := strings.CutPrefix(query, "INSERT INTO ")
	if !ok {
		return nil, fmt.Errorf("unexpected SQL: %s", query)
	}
	table, _, _ := strings.Cut(insert, " ")
	m.inserts[table] = append(m.inserts[table], args)
	return nil, nil
}

func (m *archiveImportDB) Model(_ any) (db.Model, error) {
	if m.createErr == nil {
		return nil, fmt.Errorf("unexpected account creation")
	}
	return archiveUserModel{mutation: archiveUserMutation{err: m.createErr}}, nil
}

type archiveUserModel struct {
	db.Model
	mutation archiveUserMutation
}

func (m archiveUserModel) Mutation() db.Mutator { return m.mutation }

type archiveUserMutation struct {
	db.Mutator
	err error
}

func (m archiveUserMutation) Create(context.Context, *entity.Entity) (any, error) {
	return nil, m.err
}
