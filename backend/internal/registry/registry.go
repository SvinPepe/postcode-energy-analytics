package registry

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

//go:embed schema.sql
var Schema string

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

	archiveScope bool
}
type Branch struct {
	ID     string `json:"branch_id"`
	Name   string `json:"name"`
	Region string `json:"region_id"`
	Area   string `json:"area_m2"`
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
	Branch(context.Context, string) (Branch, error)
	Branches(context.Context, []string) ([]Branch, error)
	Catalog(context.Context) (Catalog, error)
	ListPhotos(context.Context, string) ([]Photo, error)
	SavePhoto(context.Context, string, string, []byte) (Photo, error)
	GetPhoto(context.Context, string, string) (Photo, []byte, error)
	DeletePhoto(context.Context, string, string) error
}

type Store struct {
	DB       *sql.DB
	PhotoDir string
}

func (s Store) Actor(ctx context.Context, id string) (Actor, error) {
	a := Actor{UserID: id, BranchIDs: []string{}}
	var branch, region sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT u.username,a.role,a.branch_id,a.region_id,
 EXISTS (SELECT 1 FROM archive_users x WHERE x.user_id=a.user_id)
 FROM actors a JOIN public.users u ON u.id=a.user_id WHERE a.user_id=$1 AND u.active AND u.deleted_at IS NULL`,
		id).Scan(&a.Login, &a.Role, &branch, &region, &a.archiveScope)
	if err != nil {
		return a, err
	}
	var rows *sql.Rows
	if a.archiveScope {
		rows, err = s.DB.QueryContext(ctx, `SELECT branch_id FROM actor_branch_access
 WHERE user_id=$1 ORDER BY branch_id`, id)
	} else {
		rows, err = s.DB.QueryContext(ctx, `SELECT branch_id FROM branches
 WHERE $1='admin' OR ($2<>'' AND branch_id=$2) OR ($3<>'' AND region_id=$3) ORDER BY branch_id`, a.Role, branch.String, region.String)
	}
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var branchID string
		if err := rows.Scan(&branchID); err != nil {
			return a, err
		}
		a.BranchIDs = append(a.BranchIDs, branchID)
	}
	return a, rows.Err()
}

func (s Store) Branch(ctx context.Context, id string) (Branch, error) {
	var b Branch
	err := s.DB.QueryRowContext(ctx, "SELECT branch_id,name,region_id,area_m2::text FROM branches WHERE branch_id=$1", id).Scan(&b.ID, &b.Name, &b.Region, &b.Area)
	return b, err
}

func (s Store) Branches(ctx context.Context, ids []string) ([]Branch, error) {
	if len(ids) == 0 {
		return []Branch{}, nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	query := "SELECT branch_id,name,region_id,area_m2::text FROM branches WHERE branch_id IN (" + strings.Join(placeholders, ",") + ") ORDER BY branch_id"
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]Branch, 0, len(ids))
	for rows.Next() {
		var b Branch
		if err := rows.Scan(&b.ID, &b.Name, &b.Region, &b.Area); err != nil {
			return nil, err
		}
		list = append(list, b)
	}
	return list, rows.Err()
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
	Record     Action = "record"
	Request    Action = "request"
	Assign     Action = "assign"
	PhotoWrite Action = "photo_write"
	ResetDemo  Action = "reset_demo"
)

func (a Actor) Allows(action Action, branch string) bool {
	if branch != "" && (a.Role != "admin" || a.archiveScope) && !slices.Contains(a.BranchIDs, branch) {
		return false
	}
	switch action {
	case Read:
		return true
	case Record:
		return a.Role == "employee"
	case Request:
		return a.Role == "regional_manager"
	case Assign:
		return a.Role == "operations"
	case PhotoWrite:
		return a.Role == "admin" || a.Role == "branch_manager" || a.Role == "employee"
	case ResetDemo:
		// An archive admin is scoped to listed branches and cannot see А and Б.
		return a.Role == "admin" && !a.archiveScope
	}
	return false
}
