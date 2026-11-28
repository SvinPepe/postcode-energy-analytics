package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"postcode.energy/backend/internal/analytics"
	"postcode.energy/backend/internal/metering"
	"postcode.energy/backend/internal/operations"
	"postcode.energy/backend/internal/registry"
)

type fakeAuth map[string]string

func (f fakeAuth) UserID(token string) (string, error) {
	id, ok := f[token]
	if !ok {
		return "", errors.New("bad token")
	}
	return id, nil
}

type fakeRegistry struct {
	actors   map[string]registry.Actor
	branches map[string]registry.Branch
	photos   map[string]registry.Photo
	bytes    map[string][]byte
}

func (f *fakeRegistry) Actor(_ context.Context, id string) (registry.Actor, error) {
	a, ok := f.actors[id]
	if !ok {
		return registry.Actor{}, sql.ErrNoRows
	}
	return a, nil
}

func (f *fakeRegistry) Branch(_ context.Context, id string) (registry.Branch, error) {
	b, ok := f.branches[id]
	if !ok {
		return registry.Branch{}, sql.ErrNoRows
	}
	return b, nil
}

func (f *fakeRegistry) Branches(_ context.Context, ids []string) ([]registry.Branch, error) {
	res := make([]registry.Branch, 0, len(ids))
	for _, id := range ids {
		if b, ok := f.branches[id]; ok {
			res = append(res, b)
		}
	}
	return res, nil
}

func (f *fakeRegistry) ListPhotos(_ context.Context, branch string) ([]registry.Photo, error) {
	res := []registry.Photo{}
	for _, p := range f.photos {
		if p.BranchID == branch {
			res = append(res, p)
		}
	}
	return res, nil
}

func (f *fakeRegistry) SavePhoto(_ context.Context, branch, filename string, data []byte) (registry.Photo, error) {
	if len(data) == 0 {
		return registry.Photo{}, registry.ErrInvalid
	}
	if len(data) > registry.MaxPhotoBytes {
		return registry.Photo{}, registry.ErrTooLarge
	}
	ct := http.DetectContentType(data)
	if ct != "image/png" && ct != "image/jpeg" && ct != "image/webp" {
		return registry.Photo{}, registry.ErrUnsupportedMedia
	}
	id := "00000000-0000-4000-8000-000000000099"
	p := registry.Photo{
		ID:          id,
		BranchID:    branch,
		Filename:    filename,
		ContentType: ct,
		SizeBytes:   int64(len(data)),
		CreatedAt:   time.Date(2026, 10, 31, 10, 0, 0, 0, time.UTC),
	}
	f.photos[id] = p
	f.bytes[id] = data
	return p, nil
}

func (f *fakeRegistry) GetPhoto(_ context.Context, branch, photoID string) (registry.Photo, []byte, error) {
	p, ok := f.photos[photoID]
	if !ok || p.BranchID != branch {
		return registry.Photo{}, nil, sql.ErrNoRows
	}
	return p, f.bytes[photoID], nil
}

func (f *fakeRegistry) DeletePhoto(_ context.Context, branch, photoID string) error {
	p, ok := f.photos[photoID]
	if !ok || p.BranchID != branch {
		return sql.ErrNoRows
	}
	delete(f.photos, photoID)
	delete(f.bytes, photoID)
	return nil
}

type fakeUsage struct{}

func (fakeUsage) Calculation(_ context.Context, k metering.Key) (metering.Calculation, error) {
	return metering.Calculation{Key: k, ID: "calc-1", Unit: "м³", Coverage: "complete", CostStatus: "complete", Meters: []metering.Contribution{}}, nil
}
func (fakeUsage) Record(_ context.Context, _ string, _ []metering.Reading, _ bool) (metering.ImportResult, error) {
	return metering.ImportResult{Inserted: 1}, nil
}

type fakeInsights struct{}

func (fakeInsights) Alerts(_ context.Context, _ metering.Key) ([]analytics.Alert, error) {
	return []analytics.Alert{}, nil
}

type fakeWorks struct{}

func (fakeWorks) List(_ context.Context, _ string) ([]operations.Work, error) {
	return []operations.Work{}, nil
}
func (fakeWorks) Get(_ context.Context, _, id string) (operations.Work, error) {
	if id == "bad" {
		return operations.Work{}, metering.ErrInvalid
	}
	return operations.Work{}, sql.ErrNoRows
}
func (fakeWorks) Request(_ context.Context, k metering.Key, alert string) (operations.Work, error) {
	return operations.Work{ID: "00000000-0000-4000-8000-000000000001", BranchID: k.BranchID, AlertID: alert, Status: "requested"}, nil
}
func (fakeWorks) Assign(_ context.Context, branch, id, assignee, due string) (operations.Work, error) {
	return operations.Work{ID: id, BranchID: branch, Status: "assigned", Assignee: &assignee, DueDate: &due}, nil
}

func newTestMux() http.Handler {
	reg := &fakeRegistry{
		actors: map[string]registry.Actor{
			"u-emp": {UserID: "u-emp", Login: "employee", Role: "employee", BranchIDs: []string{"branch-b"}},
			"u-mgr": {UserID: "u-mgr", Login: "manager", Role: "regional_manager", BranchIDs: []string{"branch-a", "branch-b"}},
			"u-adm": {UserID: "u-adm", Login: "admin", Role: "admin", BranchIDs: []string{"branch-a", "branch-b"}},
		},
		branches: map[string]registry.Branch{
			"branch-a": {ID: "branch-a", Name: "Отделение А", Region: "77", Area: "120"},
			"branch-b": {ID: "branch-b", Name: "Отделение Б", Region: "77", Area: "150"},
		},
		photos: map[string]registry.Photo{},
		bytes:  map[string][]byte{},
	}
	srv := Server{
		Auth:     fakeAuth{"t-emp": "u-emp", "t-mgr": "u-mgr", "t-adm": "u-adm"},
		Registry: reg,
		Usage:    fakeUsage{},
		Insights: fakeInsights{},
		Works:    fakeWorks{},
	}
	mux := http.NewServeMux()
	srv.Routes(mux)
	return mux
}

func doReq(h http.Handler, method, path, token string, body []byte, contentType string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAuthAndBranchAccess(t *testing.T) {
	h := newTestMux()

	if res := doReq(h, "GET", "/api/v1/me", "", nil, ""); res.Code != 401 {
		t.Fatalf("missing auth = %d, want 401", res.Code)
	}
	if res := doReq(h, "GET", "/api/v1/me", "bad", nil, ""); res.Code != 401 {
		t.Fatalf("invalid token = %d, want 401", res.Code)
	}
	if res := doReq(h, "GET", "/api/v1/branches/branch-a", "t-emp", nil, ""); res.Code != 403 {
		t.Fatalf("cross-branch employee = %d, want 403", res.Code)
	}
	if res := doReq(h, "GET", "/api/v1/branches/missing", "t-emp", nil, ""); res.Code != 403 {
		t.Fatalf("non-admin unknown branch = %d, want 403", res.Code)
	}
	if res := doReq(h, "GET", "/api/v1/branches/missing", "t-adm", nil, ""); res.Code != 404 {
		t.Fatalf("admin unknown branch = %d, want 404", res.Code)
	}
	if res := doReq(h, "GET", "/api/v1/branches/missing/works", "t-adm", nil, ""); res.Code != 404 {
		t.Fatalf("admin unknown branch works = %d, want 404", res.Code)
	}
	if res := doReq(h, "GET", "/api/v1/branches", "t-mgr", nil, ""); res.Code != 200 {
		t.Fatalf("branches = %d, want 200", res.Code)
	}
}

func TestValidationAndPayloadLimits(t *testing.T) {
	h := newTestMux()

	// Unknown JSON field returns 400.
	if res := doReq(h, "PUT", "/api/v1/branches/branch-b/reading", "t-emp", []byte(`{"meter_id":"m","reading_date":"2026-10-31","value":"1","extra":1}`), "application/json"); res.Code != 400 {
		t.Fatalf("unknown field = %d, want 400", res.Code)
	}
	// Bad work UUID returns 400.
	if res := doReq(h, "GET", "/api/v1/branches/branch-b/works/bad", "t-mgr", nil, ""); res.Code != 400 {
		t.Fatalf("bad uuid = %d, want 400", res.Code)
	}
	// Oversized JSON body returns 413.
	huge := `{"meter_id":"` + strings.Repeat("a", (2<<20)+100) + `","reading_date":"2026-10-31","value":"1"}`
	if res := doReq(h, "PUT", "/api/v1/branches/branch-b/reading", "t-emp", []byte(huge), "application/json"); res.Code != 413 {
		t.Fatalf("oversized body = %d, want 413", res.Code)
	}
}

func TestPhotoLifecycleAndRBAC(t *testing.T) {
	h := newTestMux()

	makeMultipart := func(filename string, payload []byte) ([]byte, string) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		fw, _ := w.CreateFormFile("file", filename)
		_, _ = fw.Write(payload)
		_ = w.Close()
		return buf.Bytes(), w.FormDataContentType()
	}

	// Unsupported MIME type -> 415.
	body, ct := makeMultipart("note.txt", []byte("hello text"))
	if res := doReq(h, "POST", "/api/v1/branches/branch-b/photos", "t-emp", body, ct); res.Code != 415 {
		t.Fatalf("unsupported media = %d, want 415", res.Code)
	}

	// Manager cannot upload photo -> 403.
	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13, 'I', 'H', 'D', 'R'}
	body, ct = makeMultipart("b.png", png)
	if res := doReq(h, "POST", "/api/v1/branches/branch-b/photos", "t-mgr", body, ct); res.Code != 403 {
		t.Fatalf("manager photo upload = %d, want 403", res.Code)
	}

	// Employee uploads PNG to own branch -> 201.
	res := doReq(h, "POST", "/api/v1/branches/branch-b/photos", "t-emp", body, ct)
	if res.Code != 201 {
		t.Fatalf("employee photo upload = %d, want 201 (%s)", res.Code, res.Body.String())
	}
	var photo registry.Photo
	if err := json.Unmarshal(res.Body.Bytes(), &photo); err != nil {
		t.Fatal(err)
	}

	// Manager (same region) can read photo binary -> 200.
	imgRes := doReq(h, "GET", "/api/v1/branches/branch-b/photos/"+photo.ID, "t-mgr", nil, "")
	if imgRes.Code != 200 || imgRes.Header().Get("Content-Type") != "image/png" || !bytes.Equal(imgRes.Body.Bytes(), png) {
		t.Fatalf("get photo = %d, ct=%q", imgRes.Code, imgRes.Header().Get("Content-Type"))
	}

	// Employee deletes own branch photo -> 204.
	if delRes := doReq(h, "DELETE", "/api/v1/branches/branch-b/photos/"+photo.ID, "t-emp", nil, ""); delRes.Code != 204 {
		t.Fatalf("delete photo = %d, want 204", delRes.Code)
	}
}
