package registry

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestActorAllows(t *testing.T) {
	cases := []struct {
		name   string
		actor  Actor
		action Action
		branch string
		want   bool
	}{
		{"employee read own", Actor{Role: "employee", BranchIDs: []string{"branch-b"}}, Read, "branch-b", true},
		{"employee read foreign", Actor{Role: "employee", BranchIDs: []string{"branch-b"}}, Read, "branch-a", false},
		{"employee record own", Actor{Role: "employee", BranchIDs: []string{"branch-b"}}, Record, "branch-b", true},
		{"employee photo own", Actor{Role: "employee", BranchIDs: []string{"branch-b"}}, PhotoWrite, "branch-b", true},
		{"employee request forbidden", Actor{Role: "employee", BranchIDs: []string{"branch-b"}}, Request, "branch-b", false},
		{"head photo own", Actor{Role: "branch_manager", BranchIDs: []string{"branch-a"}}, PhotoWrite, "branch-a", true},
		{"head record own", Actor{Role: "branch_manager", BranchIDs: []string{"branch-a"}}, Record, "branch-a", true},
		{"head record foreign", Actor{Role: "branch_manager", BranchIDs: []string{"branch-a"}}, Record, "branch-b", false},
		{"head perform own", Actor{Role: "branch_manager", BranchIDs: []string{"branch-a"}}, Perform, "branch-a", true},
		{"head assign forbidden", Actor{Role: "branch_manager", BranchIDs: []string{"branch-a"}}, Assign, "branch-a", false},
		{"city plans in city", Actor{Role: "city_manager", BranchIDs: []string{"branch-a"}}, PlanWork, "branch-a", true},
		{"city request outside city forbidden", Actor{Role: "city_manager", BranchIDs: []string{"branch-a"}}, Request, "branch-b", false},
		{"federal manager cannot request work", Actor{Role: "federal_manager", BranchIDs: []string{"branch-a"}}, Request, "branch-a", false},
		{"manager request allowed", Actor{Role: "regional_manager", BranchIDs: []string{"branch-a", "branch-b"}}, Request, "branch-b", true},
		{"manager clarify allowed", Actor{Role: "regional_manager", BranchIDs: []string{"branch-a", "branch-b"}}, Clarify, "branch-b", true},
		{"head clarify allowed", Actor{Role: "branch_manager", BranchIDs: []string{"branch-a"}}, Clarify, "branch-a", true},
		{"employee clarify forbidden", Actor{Role: "employee", BranchIDs: []string{"branch-b"}}, Clarify, "branch-b", false},
		{"operations clarify forbidden", Actor{Role: "operations", BranchIDs: []string{"branch-b"}}, Clarify, "branch-b", false},
		{"federal clarify forbidden", Actor{Role: "federal_manager", BranchIDs: []string{"branch-b"}}, Clarify, "branch-b", false},
		{"manager photo forbidden", Actor{Role: "regional_manager", BranchIDs: []string{"branch-a", "branch-b"}}, PhotoWrite, "branch-b", false},
		{"operations assign allowed", Actor{Role: "operations", BranchIDs: []string{"branch-a", "branch-b"}}, Assign, "branch-b", true},
		{"operations photo forbidden", Actor{Role: "operations", BranchIDs: []string{"branch-a", "branch-b"}}, PhotoWrite, "branch-b", false},
		{"admin read unknown passes Allows", Actor{Role: "admin", BranchIDs: []string{"branch-a"}}, Read, "missing", true},
		{"archive admin read assigned", Actor{Role: "admin", archiveScope: true, BranchIDs: []string{"OPS-47-005"}}, Read, "OPS-47-005", true},
		{"archive admin read demo forbidden", Actor{Role: "admin", archiveScope: true, BranchIDs: []string{"OPS-47-005"}}, Read, "branch-a", false},
		{"admin photo allowed", Actor{Role: "admin", BranchIDs: []string{"branch-a"}}, PhotoWrite, "branch-a", true},
		{"admin record forbidden", Actor{Role: "admin", BranchIDs: []string{"branch-a"}}, Record, "branch-a", false},
		{"admin demo reset allowed", Actor{Role: "admin"}, ResetDemo, "", true},
		{"archive admin demo reset forbidden", Actor{Role: "admin", archiveScope: true}, ResetDemo, "", false},
		{"manager demo reset forbidden", Actor{Role: "regional_manager", BranchIDs: []string{"branch-a"}}, ResetDemo, "", false},
		{"admin administers", Actor{Role: "admin"}, Administer, "", true},
		{"archive admin cannot administer", Actor{Role: "admin", archiveScope: true}, Administer, "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.actor.Allows(c.action, c.branch); got != c.want {
				t.Fatalf("Allows(%q, %q) = %v, want %v", c.action, c.branch, got, c.want)
			}
		})
	}
}

func TestStoreActorAndBranches(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := Store{DB: db}
	ctx := context.Background()

	mock.ExpectQuery("SELECT a.user_id::text, u.username, a.role").
		WithArgs("user-1").
		WillReturnRows(sqlmock.NewRows([]string{"user_id", "username", "role", "display_name", "active", "region_id", "city_id", "branch_id", "archive_scope", "branch_ids"}).
			AddRow("user-1", "manager", "regional_manager", "manager", true, "77", "", "", false, `["branch-a","branch-b"]`))

	actor, err := s.Actor(ctx, "user-1")
	if err != nil {
		t.Fatalf("Actor error: %v", err)
	}
	if actor.Login != "manager" || len(actor.BranchIDs) != 2 {
		t.Fatalf("unexpected actor: %+v", actor)
	}

	empty, err := s.Branches(ctx, nil, BranchFilter{})
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty Branches = %+v, %v", empty, err)
	}

	mock.ExpectQuery("SELECT b.branch_id,b.name,b.region_id,b.area_m2::text").
		WithArgs("77", "", "branch-a", "branch-b").
		WillReturnRows(sqlmock.NewRows([]string{"branch_id", "name", "region_id", "area_m2", "region_name", "type_id", "type_name", "address"}).
			AddRow("branch-a", "Отделение А", "77", "120", "", "", "", "").
			AddRow("branch-b", "Отделение Б", "77", "150", "", "", "", ""))

	branches, err := s.Branches(ctx, []string{"branch-a", "branch-b"}, BranchFilter{RegionID: "77"})
	if err != nil || len(branches) != 2 || branches[1].Area != "150" {
		t.Fatalf("Branches = %+v, %v", branches, err)
	}

	mock.ExpectQuery("SELECT b.branch_id,b.name,b.region_id,b.area_m2::text").
		WithArgs("47", "district", "branch-a", "OPS-47-005").
		WillReturnRows(sqlmock.NewRows([]string{"branch_id", "name", "region_id", "area_m2", "region_name", "type_id", "type_name", "address"}).
			AddRow("OPS-47-005", "ОПС Тосно · 05", "47", "150", "Ленинградская область", "district", "Районное", "Тосно, Демо-проезд, дом 105"))

	filtered, err := s.Branches(ctx, []string{"branch-a", "OPS-47-005"}, BranchFilter{RegionID: "47", TypeID: "district"})
	if err != nil || len(filtered) != 1 || filtered[0].ID != "OPS-47-005" || filtered[0].TypeName != "Районное" || filtered[0].Address == "" {
		t.Fatalf("filtered Branches = %+v, %v", filtered, err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestStoreBranchCard(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := Store{DB: db}
	ctx := context.Background()

	branchCols := []string{
		"branch_id", "name", "region_id", "area_m2", "region_name", "type_id", "type_name",
		"address", "floors", "employee_name", "manager_name", "consumer_category", "includes_vat", "employee_id", "manager_id",
	}

	// Archive branch with full details, opening hours, and equipment.
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT b.branch_id,b.name,b.region_id,b.area_m2::text").
		WithArgs("OPS-47-005").
		WillReturnRows(sqlmock.NewRows(branchCols).AddRow(
			"OPS-47-005", "ОПС Тосно · 05", "47", "150", "Ленинградская область", "district", "Районное",
			"Тосно, Демо-проезд, дом 105", 1, "Оператор · OPS-47-005", "Руководитель · OPS-47-005",
			"Прочие потребители", false, "employee-uuid", "manager-uuid",
		))
	mock.ExpectQuery("SELECT iso_weekday,left\\(opens_at::text,5\\),left\\(closes_at::text,5\\) FROM opening_hours").
		WithArgs("OPS-47-005").
		WillReturnRows(sqlmock.NewRows([]string{"iso_weekday", "opens_at", "closes_at"}).
			AddRow(1, "09:00", "18:00").
			AddRow(7, nil, nil))
	mock.ExpectQuery("SELECT e.equipment_id,e.equipment_type,t.name,e.label,e.active FROM equipment").
		WithArgs("OPS-47-005").
		WillReturnRows(sqlmock.NewRows([]string{"equipment_id", "equipment_type", "name", "label", "active"}).
			AddRow("EQ-OPS-47-005-EL", "meter", "Прибор учёта", "Счётчик · Электроэнергия", true).
			AddRow("EQ-OPS-47-005-door", "door", "Входная группа", "Входная группа", false))
	mock.ExpectCommit()

	card, err := s.Branch(ctx, "OPS-47-005")
	if err != nil {
		t.Fatalf("Branch(OPS-47-005) error: %v", err)
	}
	if card.ID != "OPS-47-005" || card.RegionName != "Ленинградская область" || card.TypeID != "district" ||
		card.Address != "Тосно, Демо-проезд, дом 105" || card.Floors == nil || *card.Floors != 1 ||
		card.EmployeeName != "Оператор · OPS-47-005" || card.ManagerName != "Руководитель · OPS-47-005" ||
		card.ConsumerCategory != "Прочие потребители" || card.IncludesVAT {
		t.Fatalf("unexpected card header: %+v", card)
	}
	if len(card.OpeningHours) != 2 || card.OpeningHours[0].OpensAt == nil || *card.OpeningHours[0].OpensAt != "09:00" ||
		card.OpeningHours[1].OpensAt != nil || card.OpeningHours[1].ClosesAt != nil {
		t.Fatalf("unexpected opening hours: %+v", card.OpeningHours)
	}
	if len(card.Equipment) != 2 || card.Equipment[0].ID != "EQ-OPS-47-005-EL" || card.Equipment[1].Active {
		t.Fatalf("unexpected equipment: %+v", card.Equipment)
	}

	// Demo branch without regions / branch_details / hours / equipment rows.
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT b.branch_id,b.name,b.region_id,b.area_m2::text").
		WithArgs("branch-a").
		WillReturnRows(sqlmock.NewRows(branchCols).AddRow(
			"branch-a", "Отделение А", "77", "120", "", "", "",
			"", nil, "", "", "Прочие потребители", false, nil, nil,
		))
	mock.ExpectQuery("SELECT iso_weekday,left\\(opens_at::text,5\\),left\\(closes_at::text,5\\) FROM opening_hours").
		WithArgs("branch-a").
		WillReturnRows(sqlmock.NewRows([]string{"iso_weekday", "opens_at", "closes_at"}))
	mock.ExpectQuery("SELECT e.equipment_id,e.equipment_type,t.name,e.label,e.active FROM equipment").
		WithArgs("branch-a").
		WillReturnRows(sqlmock.NewRows([]string{"equipment_id", "equipment_type", "name", "label", "active"}))
	mock.ExpectCommit()

	demo, err := s.Branch(ctx, "branch-a")
	if err != nil {
		t.Fatalf("Branch(branch-a) error: %v", err)
	}
	if demo.Floors != nil || demo.OpeningHours == nil || len(demo.OpeningHours) != 0 || demo.Equipment == nil || len(demo.Equipment) != 0 {
		t.Fatalf("unexpected demo card: %+v", demo)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveActorWithAllGrantsRevoked(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	const userID = "archive-manager"
	mock.ExpectQuery("SELECT a.user_id::text, u.username, a.role").
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"user_id", "username", "role", "display_name", "active", "region_id", "city_id", "branch_id", "archive_scope", "branch_ids"}).
			AddRow(userID, "USR-REGIONAL_MANAGER-47", "regional_manager", "Менеджер", true, "47", "", "", true, `[]`))

	actor, err := (Store{DB: db}).Actor(context.Background(), userID)
	if err != nil {
		t.Fatal(err)
	}
	if len(actor.BranchIDs) != 0 || actor.Allows(Read, "OPS-47-005") {
		t.Fatalf("unexpected restored access: %+v", actor)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestStorePhotos(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	dir := t.TempDir()
	s := Store{DB: db, PhotoDir: dir}
	ctx := context.Background()

	if _, err := s.SavePhoto(ctx, "branch-a", "empty.png", nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid, got %v", err)
	}
	if _, err := s.SavePhoto(ctx, "branch-a", "big.png", make([]byte, MaxPhotoBytes+1)); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("expected ErrTooLarge, got %v", err)
	}
	if _, err := s.SavePhoto(ctx, "branch-a", "note.txt", []byte("not an image at all")); !errors.Is(err, ErrUnsupportedMedia) {
		t.Fatalf("expected ErrUnsupportedMedia, got %v", err)
	}

	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 31, 10, 0, 0, 0, time.UTC)
	mock.ExpectQuery("INSERT INTO branch_photos").
		WithArgs(sqlmock.AnyArg(), "branch-a", sqlmock.AnyArg(), "facade.png", "image/png", int64(len(png))).
		WillReturnRows(sqlmock.NewRows([]string{"created_at"}).AddRow(now))

	photo, err := s.SavePhoto(ctx, "branch-a", "../../evil/facade.png", png)
	if err != nil {
		t.Fatalf("SavePhoto error: %v", err)
	}
	if photo.Filename != "facade.png" || photo.ContentType != "image/png" {
		t.Fatalf("unexpected photo metadata: %+v", photo)
	}
	storedPath := filepath.Join(dir, photo.ID+".png")
	if _, err := os.Stat(storedPath); err != nil {
		t.Fatalf("expected stored file %s: %v", storedPath, err)
	}

	mock.ExpectQuery("SELECT photo_id::text,branch_id,filename,content_type,size_bytes,created_at").
		WithArgs("branch-a").
		WillReturnRows(sqlmock.NewRows([]string{"photo_id", "branch_id", "filename", "content_type", "size_bytes", "created_at"}).
			AddRow(photo.ID, "branch-a", "facade.png", "image/png", int64(len(png)), now))
	listed, err := s.ListPhotos(ctx, "branch-a")
	if err != nil || len(listed) != 1 || listed[0].ID != photo.ID {
		t.Fatalf("ListPhotos = %+v, %v", listed, err)
	}

	if _, _, err := s.GetPhoto(ctx, "branch-a", "bad-uuid"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid on bad uuid, got %v", err)
	}
	mock.ExpectQuery("SELECT photo_id::text,branch_id,storage_key,filename,content_type,size_bytes,created_at").
		WithArgs("branch-a", "00000000-0000-4000-8000-000000000099").
		WillReturnError(sql.ErrNoRows)
	if _, _, err := s.GetPhoto(ctx, "branch-a", "00000000-0000-4000-8000-000000000099"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expected sql.ErrNoRows for missing photo, got %v", err)
	}
	mock.ExpectQuery("SELECT photo_id::text,branch_id,storage_key,filename,content_type,size_bytes,created_at").
		WithArgs("branch-a", photo.ID).
		WillReturnRows(sqlmock.NewRows([]string{"photo_id", "branch_id", "storage_key", "filename", "content_type", "size_bytes", "created_at"}).
			AddRow(photo.ID, "branch-a", photo.ID+".png", "facade.png", "image/png", int64(len(png)), now))
	gotMeta, gotBytes, err := s.GetPhoto(ctx, "branch-a", photo.ID)
	if err != nil || gotMeta.ID != photo.ID || string(gotBytes) != string(png) {
		t.Fatalf("GetPhoto mismatch: %+v, len=%d, err=%v", gotMeta, len(gotBytes), err)
	}

	mock.ExpectQuery("DELETE FROM branch_photos").
		WithArgs("branch-a", photo.ID).
		WillReturnRows(sqlmock.NewRows([]string{"storage_key"}).AddRow(photo.ID + ".png"))
	if err := s.DeletePhoto(ctx, "branch-a", photo.ID); err != nil {
		t.Fatalf("DeletePhoto error: %v", err)
	}
	if _, err := os.Stat(storedPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected file removed, got %v", err)
	}

	// Verify DB rollback removes orphaned file.
	mock.ExpectQuery("INSERT INTO branch_photos").
		WillReturnError(errors.New("db fail"))
	if _, err := s.SavePhoto(ctx, "branch-a", "fail.png", png); err == nil {
		t.Fatal("expected error when DB insert fails")
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".png") {
			t.Fatalf("orphaned file left behind: %s", e.Name())
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
