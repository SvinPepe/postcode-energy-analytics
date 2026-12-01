package registry

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"postcode.energy/backend/internal/migrate"
)

//go:embed schema.sql
var Schema string

//go:embed migrations/*.sql
var migrationFiles embed.FS

var Migrations = migrate.MustLoad("registry", migrationFiles)

const MaxPhotoBytes = 5 << 20

var (
	ErrInvalid          = errors.New("некорректные данные")
	ErrTooLarge         = errors.New("размер файла превышает 5 МБ")
	ErrUnsupportedMedia = errors.New("поддерживаются только изображения JPEG, PNG и WebP")
)

type Account struct{ Login, Role, Branch, Region string }

var DemoAccounts = []Account{
	{"employee", "employee", "branch-b", ""},
	{"head", "branch_manager", "branch-a", ""},
	{"manager", "regional_manager", "", "77"},
	{"operations", "operations", "", "77"},
	{"admin", "admin", "", ""},
}

type Actor struct {
	UserID    string   `json:"user_id"`
	Login     string   `json:"login"`
	Role      string   `json:"role"`
	BranchIDs []string `json:"branch_ids"`
	RegionID  string   `json:"region_id,omitempty"`
	CityID    string   `json:"city_id,omitempty"`
	BranchID  string   `json:"branch_id,omitempty"`

	archiveScope bool
}
type Photo struct {
	ID          string    `json:"photo_id"`
	BranchID    string    `json:"branch_id"`
	Filename    string    `json:"filename"`
	ContentType string    `json:"content_type"`
	SizeBytes   int64     `json:"size_bytes"`
	CreatedAt   time.Time `json:"created_at"`
}

type Repository interface {
	Actor(context.Context, string) (Actor, error)
	Branch(context.Context, string) (BranchCard, error)
	Branches(context.Context, []string, BranchFilter) ([]Branch, error)
	Catalog(context.Context) (Catalog, error)
	ListPhotos(context.Context, string) ([]Photo, error)
	SavePhoto(context.Context, string, string, []byte) (Photo, error)
	GetPhoto(context.Context, string, string) (Photo, []byte, error)
	DeletePhoto(context.Context, string, string) error
}

type Store struct {
	DB            *sql.DB
	PhotoDir      string
	RefreshBranch func(context.Context, *sql.Tx, string) error
}

func (s Store) Actor(ctx context.Context, id string) (Actor, error) {
	account, err := scanAccount(s.DB.QueryRowContext(ctx, accountQuery+
		` WHERE a.user_id=$1 AND u.active AND u.deleted_at IS NULL`, id))
	return account.Actor, err
}

var imageExtensions = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
}

func sanitizeFilename(name, ext string) string {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == ".." || base == "/" || base == `\` {
		return "photo" + ext
	}
	if utf8.RuneCountInString(base) > 120 {
		runes := []rune(base)
		base = string(runes[:120])
	}
	return base
}

func (s Store) ListPhotos(ctx context.Context, branch string) ([]Photo, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT photo_id::text,branch_id,filename,content_type,size_bytes,created_at
 FROM branch_photos WHERE branch_id=$1 ORDER BY created_at DESC, photo_id`, branch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Photo{}
	for rows.Next() {
		var p Photo
		if err := rows.Scan(&p.ID, &p.BranchID, &p.Filename, &p.ContentType, &p.SizeBytes, &p.CreatedAt); err != nil {
			return nil, err
		}
		p.CreatedAt = p.CreatedAt.UTC()
		list = append(list, p)
	}
	return list, rows.Err()
}

func (s Store) SavePhoto(ctx context.Context, branch, filename string, data []byte) (Photo, error) {
	if len(data) == 0 {
		return Photo{}, ErrInvalid
	}
	if len(data) > MaxPhotoBytes {
		return Photo{}, ErrTooLarge
	}
	if strings.TrimSpace(s.PhotoDir) == "" {
		return Photo{}, errors.New("photo storage directory is not configured")
	}
	contentType := http.DetectContentType(data)
	ext, ok := imageExtensions[contentType]
	if !ok {
		return Photo{}, ErrUnsupportedMedia
	}
	if err := os.MkdirAll(s.PhotoDir, 0o755); err != nil {
		return Photo{}, err
	}
	id := uuid.NewString()
	storageKey := id + ext
	fullPath := filepath.Join(s.PhotoDir, storageKey)
	if err := os.WriteFile(fullPath, data, 0o644); err != nil {
		return Photo{}, err
	}
	p := Photo{
		ID:          id,
		BranchID:    branch,
		Filename:    sanitizeFilename(filename, ext),
		ContentType: contentType,
		SizeBytes:   int64(len(data)),
	}
	err := s.DB.QueryRowContext(ctx, `INSERT INTO branch_photos(photo_id,branch_id,storage_key,filename,content_type,size_bytes)
 VALUES($1::uuid,$2,$3,$4,$5,$6) RETURNING created_at`,
		p.ID, p.BranchID, storageKey, p.Filename, p.ContentType, p.SizeBytes).Scan(&p.CreatedAt)
	if err != nil {
		_ = os.Remove(fullPath)
		return Photo{}, err
	}
	p.CreatedAt = p.CreatedAt.UTC()
	return p, nil
}

func (s Store) GetPhoto(ctx context.Context, branch, photoID string) (Photo, []byte, error) {
	if _, err := uuid.Parse(photoID); err != nil {
		return Photo{}, nil, ErrInvalid
	}
	var p Photo
	var storageKey string
	err := s.DB.QueryRowContext(ctx, `SELECT photo_id::text,branch_id,storage_key,filename,content_type,size_bytes,created_at
 FROM branch_photos WHERE branch_id=$1 AND photo_id=$2::uuid`, branch, photoID).
		Scan(&p.ID, &p.BranchID, &storageKey, &p.Filename, &p.ContentType, &p.SizeBytes, &p.CreatedAt)
	if err != nil {
		return Photo{}, nil, err
	}
	data, err := os.ReadFile(filepath.Join(s.PhotoDir, filepath.Base(storageKey)))
	if errors.Is(err, os.ErrNotExist) {
		return Photo{}, nil, sql.ErrNoRows
	}
	if err != nil {
		return Photo{}, nil, err
	}
	p.CreatedAt = p.CreatedAt.UTC()
	return p, data, nil
}

func (s Store) DeletePhoto(ctx context.Context, branch, photoID string) error {
	if _, err := uuid.Parse(photoID); err != nil {
		return ErrInvalid
	}
	var storageKey string
	err := s.DB.QueryRowContext(ctx, `DELETE FROM branch_photos WHERE branch_id=$1 AND photo_id=$2::uuid RETURNING storage_key`,
		branch, photoID).Scan(&storageKey)
	if err != nil {
		return err
	}
	err = os.Remove(filepath.Join(s.PhotoDir, filepath.Base(storageKey)))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

type Action string

const (
	Read       Action = "read"
	Explain    Action = "explain"
	Record     Action = "record"
	Request    Action = "request"
	Clarify    Action = "clarify"
	Assign     Action = "assign"
	Perform    Action = "perform_work"
	PlanWork   Action = "plan_work"
	PhotoWrite Action = "photo_write"
	EditFields Action = "edit_fields"
	ResetDemo  Action = "reset_demo"
	Administer Action = "administer"
)

func (a Actor) Allows(action Action, branch string) bool {
	if branch != "" && (a.Role != "admin" || a.archiveScope) && !slices.Contains(a.BranchIDs, branch) {
		return false
	}
	switch action {
	case Read:
		return true
	case Record:
		return a.Role == "employee" || a.Role == "branch_manager"
	case Request, Explain:
		return a.Role == "regional_manager" || a.Role == "city_manager"
	case Clarify:
		return a.Role == "regional_manager" || a.Role == "city_manager" || a.Role == "branch_manager"
	case Assign:
		return a.Role == "operations"
	case Perform:
		return a.Role == "operations" || a.Role == "branch_manager"
	case PlanWork:
		return a.Role == "operations" || a.Role == "admin" || a.Role == "branch_manager" || a.Role == "city_manager"
	case PhotoWrite, EditFields:
		return a.Role == "admin" || a.Role == "branch_manager" || a.Role == "employee"
	case ResetDemo, Administer:
		// An archive admin is scoped to listed branches and cannot see А and Б.
		return a.Role == "admin" && !a.archiveScope
	}
	return false
}
