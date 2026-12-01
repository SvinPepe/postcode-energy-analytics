package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"postcode.energy/backend/internal/analytics"
	"postcode.energy/backend/internal/assistant"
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
	cards    map[string]registry.BranchCard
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

func (f *fakeRegistry) Branch(_ context.Context, id string) (registry.BranchCard, error) {
	if card, ok := f.cards[id]; ok {
		return card, nil
	}
	b, ok := f.branches[id]
	if !ok {
		return registry.BranchCard{}, sql.ErrNoRows
	}
	return registry.BranchCard{Branch: b, OpeningHours: []registry.OpeningHour{}, Equipment: []registry.Equipment{}}, nil
}

func (f *fakeRegistry) Catalog(_ context.Context) (registry.Catalog, error) {
	return registry.Catalog{Resources: []registry.Resource{{ID: "water", Name: "Питьевая вода", Unit: "м³", UnitLabel: "м³"}}}, nil
}

func (f *fakeRegistry) Branches(_ context.Context, ids []string, filter registry.BranchFilter) ([]registry.Branch, error) {
	res := make([]registry.Branch, 0, len(ids))
	for _, id := range ids {
		if b, ok := f.branches[id]; ok &&
			(filter.RegionID == "" || b.Region == filter.RegionID) && (filter.TypeID == "" || b.TypeID == filter.TypeID) {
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

func (fakeUsage) Resources(context.Context, string) ([]metering.BranchResource, error) {
	return []metering.BranchResource{}, nil
}
func (fakeUsage) ImportCSV(context.Context, string, string, io.Reader) (metering.ImportReport, error) {
	return metering.ImportReport{}, nil
}
func (fakeUsage) RecordEvent(context.Context, string, string, metering.CounterEvent) (metering.ImportResult, error) {
	return metering.ImportResult{}, nil
}

func (fakeUsage) Calculation(_ context.Context, k metering.Key) (metering.Calculation, error) {
	return metering.Calculation{Key: k, ID: "calc-1", Unit: "м³", Coverage: "complete", CostStatus: "complete", Meters: []metering.Contribution{}}, nil
}

// Usage echoes the branches it was asked for, so tests see the access scope.
func (fakeUsage) Usage(_ context.Context, branches []string, resource, period string) ([]metering.MonthlyUsage, error) {
	list := []metering.MonthlyUsage{}
	for _, b := range branches {
		list = append(list, metering.MonthlyUsage{Key: metering.Key{BranchID: b, ResourceID: resource, Period: period}})
	}
	return list, nil
}
func (fakeUsage) History(_ context.Context, branch, resource, from, _ string) ([]metering.MonthlyUsage, error) {
	return []metering.MonthlyUsage{{Key: metering.Key{BranchID: branch, ResourceID: resource, Period: from}}}, nil
}
func (fakeUsage) Record(_ context.Context, author, _ string, readings []metering.Reading, _ bool) (metering.ImportResult, error) {
	if author == "" {
		return metering.ImportResult{}, errors.New("reading recorded without author")
	}
	if len(readings) == 1 && readings[0].MeterID == "decreasing" {
		return metering.ImportResult{}, fmt.Errorf("%w: на 2026-09-30 записано 1240, введено 1230", metering.ErrOrder)
	}
	return metering.ImportResult{Inserted: 1}, nil
}

type fakeInsights struct{}

// Alerts gives branch-a a not-evaluated card, branch-b a priced check and
// branch-c a cheaper one; other branches have no meters.
func (fakeInsights) Alerts(_ context.Context, k metering.Key) ([]analytics.Alert, error) {
	price := func(v string) *string { return &v }
	switch k.BranchID {
	case "branch-a":
		return []analytics.Alert{{Key: k, Queue: "insufficient_data"}}, nil
	case "branch-b":
		return []analytics.Alert{{Key: k, Queue: "check_consumption", Priority: price("302.40")}}, nil
	case "branch-c":
		return []analytics.Alert{{Key: k, Queue: "check_consumption", Priority: price("1200.00")}}, nil
	}
	return nil, sql.ErrNoRows
}

type fakeDemo struct{ resets *int }

func (d fakeDemo) Reset(context.Context) error {
	*d.resets++
	return nil
}

type fakeWorks struct{}

func (fakeWorks) List(_ context.Context, _ string) ([]operations.Work, error) {
	return []operations.Work{}, nil
}
func (fakeWorks) ListBranches(_ context.Context, branches []string) ([]operations.Work, error) {
	list := []operations.Work{}
	for _, b := range branches {
		list = append(list, operations.Work{BranchID: b})
	}
	return list, nil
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

type fakeAdmin struct {
	users    []registry.AdminUser
	branches map[string]registry.AdminBranch
}

func (f *fakeAdmin) AdminUsers(context.Context) ([]registry.AdminUser, error) {
	return f.users, nil
}

func (f *fakeAdmin) SetBranchAccess(_ context.Context, user string, branches []string) (registry.AdminUser, error) {
	if branches == nil {
		return registry.AdminUser{}, registry.ErrInvalid
	}
	for i, u := range f.users {
		if u.UserID != user {
			continue
		}
		if !u.AccessEditable {
			return registry.AdminUser{}, fmt.Errorf("%w: system admin", registry.ErrConflict)
		}
		u.BranchIDs = branches
		f.users[i] = u
		return u, nil
	}
	return registry.AdminUser{}, sql.ErrNoRows
}

func (f *fakeAdmin) AdminBranch(_ context.Context, id string) (registry.AdminBranch, error) {
	b, ok := f.branches[id]
	if !ok {
		return registry.AdminBranch{}, sql.ErrNoRows
	}
	return b, nil
}

func (f *fakeAdmin) SaveBranch(_ context.Context, id string, input registry.BranchInput, create bool) (registry.AdminBranch, error) {
	if id == "" || input.Name == "" || input.IncludesVAT == nil {
		return registry.AdminBranch{}, registry.ErrInvalid
	}
	if _, exists := f.branches[id]; create && exists {
		return registry.AdminBranch{}, fmt.Errorf("%w: duplicate", registry.ErrConflict)
	} else if !create && !exists {
		return registry.AdminBranch{}, sql.ErrNoRows
	}
	saved := registry.AdminBranch{ID: id, BranchInput: input}
	f.branches[id] = saved
	return saved, nil
}

func (f *fakeAdmin) SaveCatalogEntry(_ context.Context, kind, id string, input registry.CatalogInput, create bool) (registry.Catalog, error) {
	if kind != "resources" && kind != "branch_types" && kind != "equipment_types" && kind != "work_types" {
		return registry.Catalog{}, registry.ErrInvalid
	}
	if !create && id == "water" && input.Unit != "" && input.Unit != "м³" {
		return registry.Catalog{}, fmt.Errorf("%w: unit immutable", registry.ErrConflict)
	}
	if !create && id == "missing" {
		return registry.Catalog{}, sql.ErrNoRows
	}
	return registry.Catalog{Resources: []registry.Resource{{ID: id, Name: input.Name, Unit: "м³", UnitLabel: input.UnitLabel, ReadingStep: input.ReadingStep}}}, nil
}

type fakeTariffs struct {
	tariffs map[string]metering.AdminTariff
}

func (f *fakeTariffs) AdminTariffs(context.Context) ([]metering.AdminTariff, error) {
	list := make([]metering.AdminTariff, 0, len(f.tariffs))
	for _, t := range f.tariffs {
		list = append(list, t)
	}
	return list, nil
}

func (f *fakeTariffs) SaveTariff(_ context.Context, id string, input metering.TariffInput, create bool) (metering.AdminTariff, error) {
	if id == "" || input.IncludesVAT == nil || input.Source == "" {
		return metering.AdminTariff{}, metering.ErrInvalid
	}
	if id == "overlap" {
		return metering.AdminTariff{}, fmt.Errorf("%w: overlap", metering.ErrTariffConflict)
	}
	if _, exists := f.tariffs[id]; create && exists {
		return metering.AdminTariff{}, fmt.Errorf("%w: duplicate", metering.ErrTariffConflict)
	} else if !create && !exists {
		return metering.AdminTariff{}, sql.ErrNoRows
	}
	saved := metering.AdminTariff{ID: id, Unit: "м³", TariffInput: input}
	f.tariffs[id] = saved
	return saved, nil
}

var demoResets int

func newTestMux() http.Handler {
	opens, closes := "09:00", "18:00"
	floors := 1
	vat := false
	archiveBranch := registry.Branch{
		ID:         "OPS-47-005",
		Name:       "ОПС Тосно · 05",
		Region:     "47",
		Area:       "150",
		RegionName: "Ленинградская область",
		TypeID:     "district",
		TypeName:   "Районное",
	}
	reg := &fakeRegistry{
		actors: map[string]registry.Actor{
			"u-emp": {UserID: "u-emp", Login: "employee", Role: "employee", BranchIDs: []string{"branch-b"}},
			"u-mgr": {UserID: "u-mgr", Login: "manager", Role: "regional_manager", BranchIDs: []string{"branch-a", "branch-b"}},
			"u-adm": {UserID: "u-adm", Login: "admin", Role: "admin", BranchIDs: []string{"OPS-47-005", "branch-a", "branch-b"}},
			"u-net": {UserID: "u-net", Login: "network", Role: "regional_manager", BranchIDs: []string{"OPS-23-001", "branch-a", "branch-b", "branch-c"}},
		},
		branches: map[string]registry.Branch{
			"OPS-47-005": archiveBranch,
			"branch-a":   {ID: "branch-a", Name: "Отделение А", Region: "77", Area: "120"},
			"branch-b":   {ID: "branch-b", Name: "Отделение Б", Region: "77", Area: "150"},
		},
		cards: map[string]registry.BranchCard{
			"OPS-47-005": {
				Branch:           archiveBranch,
				Address:          "Тосно, Демо-проезд, дом 105",
				Floors:           &floors,
				EmployeeName:     "Оператор · OPS-47-005",
				ManagerName:      "Руководитель · OPS-47-005",
				ConsumerCategory: "Прочие потребители",
				IncludesVAT:      false,
				OpeningHours:     []registry.OpeningHour{{Weekday: 1, OpensAt: &opens, ClosesAt: &closes}},
				Equipment:        []registry.Equipment{{ID: "EQ-OPS-47-005-EL", TypeID: "meter", TypeName: "Прибор учёта", Label: "Счётчик · Электроэнергия", Active: true}},
			},
		},
		photos: map[string]registry.Photo{},
		bytes:  map[string][]byte{},
	}
	adm := &fakeAdmin{
		users: []registry.AdminUser{
			{Actor: reg.actors["u-adm"], DisplayName: "admin", Active: true, AccessEditable: false},
			{Actor: reg.actors["u-emp"], DisplayName: "employee", Active: true, AccessEditable: true},
		},
		branches: map[string]registry.AdminBranch{
			"OPS-47-005": {ID: "OPS-47-005", BranchInput: registry.BranchInput{Name: "ОПС Тосно · 05", RegionID: "47", Area: "150", ConsumerCategory: "Прочие потребители", IncludesVAT: &vat}},
		},
	}
	tariffs := &fakeTariffs{
		tariffs: map[string]metering.AdminTariff{
			"msk-water-oct": {ID: "msk-water-oct", Unit: "м³", TariffInput: metering.TariffInput{RegionID: "77", ResourceID: "water", Category: "Прочие потребители", IncludesVAT: &vat, From: "2026-10-01", Until: "2027-01-01", Rate: "60.48", Source: "https://mos.ru"}},
		},
	}
	srv := Server{
		Auth:          fakeAuth{"t-emp": "u-emp", "t-emp-other-session": "u-emp", "t-mgr": "u-mgr", "t-adm": "u-adm", "t-net": "u-net"},
		Registry:      reg,
		Admin:         adm,
		Usage:         fakeUsage{},
		Conversations: assistant.NewMemory(),
		Tariffs:       tariffs,
		Insights:      fakeInsights{},
		Works:         fakeWorks{},
		Demo:          fakeDemo{resets: &demoResets},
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
	// The actor is passed as author; a decreasing reading returns 409 with details.
	if res := doReq(h, "PUT", "/api/v1/branches/branch-b/reading", "t-emp", []byte(`{"meter_id":"m","reading_date":"2026-10-31","value":"1"}`), "application/json"); res.Code != 200 {
		t.Fatalf("reading with author = %d, want 200 (%s)", res.Code, res.Body.String())
	}
	res := doReq(h, "PUT", "/api/v1/branches/branch-b/reading", "t-emp", []byte(`{"meter_id":"decreasing","reading_date":"2026-10-31","value":"1230"}`), "application/json")
	if res.Code != 409 || !strings.Contains(res.Body.String(), "записано 1240") {
		t.Fatalf("decreasing reading = %d %s, want 409 with previous value", res.Code, res.Body.String())
	}
	// Unknown API routes answer with JSON, not text/plain.
	res = doReq(h, "GET", "/api/v1/does-not-exist", "", nil, "")
	if res.Code != 404 || !strings.HasPrefix(res.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("unknown route = %d %q, want JSON 404", res.Code, res.Header().Get("Content-Type"))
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

func TestNetworkRoutesUseAccessScope(t *testing.T) {
	h := newTestMux()
	decodeList := func(res *httptest.ResponseRecorder, out any) {
		t.Helper()
		if res.Code != 200 {
			t.Fatalf("status = %d %s", res.Code, res.Body.String())
		}
		if err := json.Unmarshal(res.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}

	// Cards of all accessible branches: priced checks by amount, then not-evaluated;
	// a branch without meters is skipped instead of failing the whole list.
	var cards []analytics.Alert
	decodeList(doReq(h, "GET", "/api/v1/alerts?resource_id=water&period=2026-10", "t-net", nil, ""), &cards)
	var order []string
	for _, c := range cards {
		order = append(order, c.BranchID+":"+c.Queue)
	}
	if strings.Join(order, ",") != "branch-c:check_consumption,branch-b:check_consumption,branch-a:insufficient_data" {
		t.Fatalf("network alerts order = %v", order)
	}

	var usage []metering.MonthlyUsage
	decodeList(doReq(h, "GET", "/api/v1/usage?resource_id=water&period=2026-10", "t-mgr", nil, ""), &usage)
	if len(usage) != 2 || usage[0].BranchID != "branch-a" || usage[1].Period != "2026-10" {
		t.Fatalf("network usage = %+v", usage)
	}

	var history []metering.MonthlyUsage
	decodeList(doReq(h, "GET", "/api/v1/branches/branch-b/usage?resource_id=water&from=2026-01&to=2026-10", "t-emp", nil, ""), &history)
	if len(history) != 1 || history[0].BranchID != "branch-b" {
		t.Fatalf("history = %+v", history)
	}
	if res := doReq(h, "GET", "/api/v1/branches/branch-a/usage?resource_id=water&from=2026-01&to=2026-10", "t-emp", nil, ""); res.Code != 403 {
		t.Fatalf("foreign history = %d, want 403", res.Code)
	}

	var works []operations.Work
	decodeList(doReq(h, "GET", "/api/v1/works", "t-emp", nil, ""), &works)
	if len(works) != 1 || works[0].BranchID != "branch-b" {
		t.Fatalf("employee journal = %+v", works)
	}

	var catalog registry.Catalog
	decodeList(doReq(h, "GET", "/api/v1/catalog", "t-emp", nil, ""), &catalog)
	if len(catalog.Resources) != 1 || catalog.Resources[0].UnitLabel != "м³" {
		t.Fatalf("catalog = %+v", catalog)
	}
}

func TestDemoResetIsAdminOnly(t *testing.T) {
	h := newTestMux()
	before := demoResets
	if res := doReq(h, "POST", "/api/v1/demo/reset", "t-mgr", nil, ""); res.Code != 403 || demoResets != before {
		t.Fatalf("manager reset = %d, resets %d", res.Code, demoResets-before)
	}
	if res := doReq(h, "POST", "/api/v1/demo/reset", "t-adm", nil, ""); res.Code != 200 || demoResets != before+1 {
		t.Fatalf("admin reset = %d %s, resets %d", res.Code, res.Body.String(), demoResets-before)
	}
}

func TestBranchFiltersAndCard(t *testing.T) {
	h := newTestMux()

	res := doReq(h, "GET", "/api/v1/branches?region_id=47&type_id=district", "t-adm", nil, "")
	if res.Code != 200 {
		t.Fatalf("filtered branches = %d %s", res.Code, res.Body.String())
	}
	var list []registry.Branch
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "OPS-47-005" || list[0].TypeName != "Районное" {
		t.Fatalf("filtered branches = %+v", list)
	}

	emptyRes := doReq(h, "GET", "/api/v1/branches?region_id=77&type_id=district", "t-adm", nil, "")
	if emptyRes.Code != 200 || strings.TrimSpace(emptyRes.Body.String()) != "[]" {
		t.Fatalf("empty filtered branches = %d %q, want []", emptyRes.Code, emptyRes.Body.String())
	}

	mgrRes := doReq(h, "GET", "/api/v1/branches?region_id=47", "t-mgr", nil, "")
	if mgrRes.Code != 200 || strings.TrimSpace(mgrRes.Body.String()) != "[]" {
		t.Fatalf("manager cross-region filter = %d %q, want []", mgrRes.Code, mgrRes.Body.String())
	}

	cardRes := doReq(h, "GET", "/api/v1/branches/OPS-47-005", "t-adm", nil, "")
	if cardRes.Code != 200 {
		t.Fatalf("branch card = %d %s", cardRes.Code, cardRes.Body.String())
	}
	var card registry.BranchCard
	if err := json.Unmarshal(cardRes.Body.Bytes(), &card); err != nil {
		t.Fatal(err)
	}
	if card.Address != "Тосно, Демо-проезд, дом 105" || card.Floors == nil || *card.Floors != 1 ||
		len(card.OpeningHours) != 1 || len(card.Equipment) != 1 || card.ConsumerCategory != "Прочие потребители" {
		t.Fatalf("unexpected branch card = %+v", card)
	}

	if res := doReq(h, "GET", "/api/v1/branches/OPS-47-005", "t-emp", nil, ""); res.Code != 403 {
		t.Fatalf("foreign branch card = %d, want 403", res.Code)
	}
}

func TestAdminRoutesAndCanAdminister(t *testing.T) {
	h := newTestMux()

	var admMe, empMe struct {
		registry.Actor
		CanAdminister bool `json:"can_administer"`
	}
	if res := doReq(h, "GET", "/api/v1/me", "t-adm", nil, ""); res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &admMe) != nil || !admMe.CanAdminister {
		t.Fatalf("admin /me = %d %s", res.Code, res.Body.String())
	}
	if res := doReq(h, "GET", "/api/v1/me", "t-emp", nil, ""); res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &empMe) != nil || empMe.CanAdminister {
		t.Fatalf("employee /me = %d %s", res.Code, res.Body.String())
	}

	adminRoutes := [][2]string{
		{"GET", "/api/v1/admin/users"},
		{"PUT", "/api/v1/admin/users/u-emp/branch-access"},
		{"GET", "/api/v1/admin/branches/OPS-47-005"},
		{"POST", "/api/v1/admin/branches"},
		{"PUT", "/api/v1/admin/branches/OPS-47-005"},
		{"POST", "/api/v1/admin/catalog/resources"},
		{"PUT", "/api/v1/admin/catalog/resources/water"},
		{"GET", "/api/v1/admin/tariffs"},
		{"POST", "/api/v1/admin/tariffs"},
		{"PUT", "/api/v1/admin/tariffs/msk-water-oct"},
	}
	for _, rt := range adminRoutes {
		if res := doReq(h, rt[0], rt[1], "", nil, ""); res.Code != 401 {
			t.Fatalf("%s %s unauth = %d, want 401", rt[0], rt[1], res.Code)
		}
		if res := doReq(h, rt[0], rt[1], "t-mgr", nil, ""); res.Code != 403 {
			t.Fatalf("%s %s non-admin = %d, want 403", rt[0], rt[1], res.Code)
		}
	}

	if res := doReq(h, "GET", "/api/v1/admin/branches/missing", "t-adm", nil, ""); res.Code != 404 {
		t.Fatalf("unknown admin branch GET = %d, want 404", res.Code)
	}
	if res := doReq(h, "PUT", "/api/v1/admin/branches/missing", "t-adm", []byte(`{}`), "application/json"); res.Code != 404 {
		t.Fatalf("unknown admin branch PUT = %d, want 404", res.Code)
	}

	if res := doReq(h, "GET", "/api/v1/admin/users", "t-adm", nil, ""); res.Code != 200 {
		t.Fatalf("admin users = %d %s", res.Code, res.Body.String())
	}
	if res := doReq(h, "PUT", "/api/v1/admin/users/u-emp/branch-access", "t-adm", []byte(`{"branch_ids":[]}`), "application/json"); res.Code != 200 {
		t.Fatalf("revoke access = %d %s", res.Code, res.Body.String())
	}
	if res := doReq(h, "PUT", "/api/v1/admin/users/u-adm/branch-access", "t-adm", []byte(`{"branch_ids":[]}`), "application/json"); res.Code != 409 {
		t.Fatalf("admin access conflict = %d, want 409", res.Code)
	}

	branchBody := `{"branch_id":"new-ops","name":"Новое","region_id":"77","area_m2":"50","consumer_category":"Прочие потребители","includes_vat":false}`
	if res := doReq(h, "POST", "/api/v1/admin/branches", "t-adm", []byte(branchBody), "application/json"); res.Code != 201 {
		t.Fatalf("create branch = %d %s", res.Code, res.Body.String())
	}
	if res := doReq(h, "POST", "/api/v1/admin/branches", "t-adm", []byte(branchBody), "application/json"); res.Code != 409 {
		t.Fatalf("duplicate branch = %d, want 409", res.Code)
	}
	if res := doReq(h, "PUT", "/api/v1/admin/branches/OPS-47-005", "t-adm", []byte(branchBody), "application/json"); res.Code != 400 {
		t.Fatalf("PUT branch with branch_id = %d, want 400", res.Code)
	}
	updateBranchBody := `{"name":"Обновлено","region_id":"47","area_m2":"150","consumer_category":"Прочие потребители","includes_vat":false}`
	if res := doReq(h, "PUT", "/api/v1/admin/branches/OPS-47-005", "t-adm", []byte(updateBranchBody), "application/json"); res.Code != 200 {
		t.Fatalf("update branch = %d %s", res.Code, res.Body.String())
	}

	if res := doReq(h, "POST", "/api/v1/admin/catalog/resources", "t-adm", []byte(`{"id":"r1","name":"Ресурс","unit":"л","unit_label":"л","reading_step":"1"}`), "application/json"); res.Code != 201 {
		t.Fatalf("create resource = %d %s", res.Code, res.Body.String())
	}
	if res := doReq(h, "PUT", "/api/v1/admin/catalog/resources/water", "t-adm", []byte(`{"name":"Вода","unit":"л","unit_label":"л","reading_step":"1"}`), "application/json"); res.Code != 409 {
		t.Fatalf("unit conflict = %d, want 409", res.Code)
	}
	if res := doReq(h, "POST", "/api/v1/admin/catalog/bogus", "t-adm", []byte(`{"id":"x","name":"X"}`), "application/json"); res.Code != 400 {
		t.Fatalf("bad catalog kind = %d, want 400", res.Code)
	}

	if res := doReq(h, "GET", "/api/v1/admin/tariffs", "t-adm", nil, ""); res.Code != 200 {
		t.Fatalf("list tariffs = %d", res.Code)
	}
	tariffFields := `"region_id":"77","resource_id":"water","consumer_category":"Прочие потребители","includes_vat":false,"valid_from":"2027-01-01","valid_until":"2027-07-01","rate_rub_per_unit":"62.00","source":"test"`
	if res := doReq(h, "POST", "/api/v1/admin/tariffs", "t-adm", []byte(`{"tariff_id":"t-new",`+tariffFields+`}`), "application/json"); res.Code != 201 {
		t.Fatalf("create tariff = %d %s", res.Code, res.Body.String())
	}
	if res := doReq(h, "POST", "/api/v1/admin/tariffs", "t-adm", []byte(`{"tariff_id":"overlap",`+tariffFields+`}`), "application/json"); res.Code != 409 {
		t.Fatalf("tariff overlap = %d, want 409", res.Code)
	}
	if res := doReq(h, "PUT", "/api/v1/admin/tariffs/msk-water-oct", "t-adm", []byte(`{`+tariffFields+`}`), "application/json"); res.Code != 200 {
		t.Fatalf("update tariff = %d %s", res.Code, res.Body.String())
	}
	if res := doReq(h, "PUT", "/api/v1/admin/tariffs/msk-water-oct", "t-adm", []byte(`{"tariff_id":"msk-water-oct",`+tariffFields+`}`), "application/json"); res.Code != 400 {
		t.Fatalf("PUT tariff with tariff_id = %d, want 400", res.Code)
	}
}

type routeWorksFake struct {
	items map[string]operations.Work
}

func (f *routeWorksFake) List(_ context.Context, _ string) ([]operations.Work, error) {
	return nil, nil
}
func (f *routeWorksFake) ListBranches(_ context.Context, _ []string) ([]operations.Work, error) {
	return nil, nil
}
func (f *routeWorksFake) Get(_ context.Context, _, id string) (operations.Work, error) {
	if w, ok := f.items[id]; ok {
		return w, nil
	}
	return operations.Work{}, sql.ErrNoRows
}
func (f *routeWorksFake) Request(_ context.Context, k metering.Key, alert string) (operations.Work, error) {
	return operations.Work{ID: "00000000-0000-4000-8000-000000000010", BranchID: k.BranchID, AlertID: alert, Status: "requested", ExecutionScope: "operations"}, nil
}
func (f *routeWorksFake) Assign(_ context.Context, branch, id, assignee, due string) (operations.Work, error) {
	w := f.items[id]
	w.Status = "assigned"
	w.Assignee = &assignee
	w.DueDate = &due
	f.items[id] = w
	return w, nil
}
func (f *routeWorksFake) SetContractor(context.Context, string, string, string) (operations.Work, error) {
	return operations.Work{}, nil
}
func (f *routeWorksFake) Plan(_ context.Context, branch string, p operations.PlanInput) (operations.Work, error) {
	wt := p.WorkType
	scope := "operations"
	if (operations.Work{WorkType: &wt}).IsBranchLocal() {
		scope = "branch"
	}
	status := "requested"
	var assignee *string
	if p.Assignee != "" {
		status = "assigned"
		a := p.Assignee
		assignee = &a
	}
	w := operations.Work{
		ID:             "00000000-0000-4000-8000-000000000099",
		BranchID:       branch,
		Title:          p.Title,
		WorkType:       &wt,
		Status:         status,
		Assignee:       assignee,
		DueDate:        &p.DueDate,
		ExecutionScope: scope,
	}
	f.items[w.ID] = w
	return w, nil
}
func (f *routeWorksFake) Transition(_ context.Context, _, id string, p operations.TransitionInput) (operations.Work, error) {
	w := f.items[id]
	w.Status = p.Status
	w.Result = p.Result
	f.items[id] = w
	return w, nil
}
func (f *routeWorksFake) Contractors(context.Context, []string) ([]operations.Contractor, error) {
	return nil, nil
}
func (f *routeWorksFake) Reminders(context.Context, []string) ([]operations.Reminder, error) {
	return nil, nil
}
func (f *routeWorksFake) ListClarifications(context.Context, string) ([]operations.Clarification, error) {
	return []operations.Clarification{{ID: "00000000-0000-4000-8000-000000000201", BranchID: "branch-b", ResourceID: "water", Period: "2026-10", Status: "open"}}, nil
}
func (f *routeWorksFake) ListBranchClarifications(context.Context, []string) ([]operations.Clarification, error) {
	return f.ListClarifications(context.Background(), "")
}
func (f *routeWorksFake) RequestClarification(_ context.Context, branch, _ string, in operations.ClarifyInput) (operations.Clarification, error) {
	return operations.Clarification{ID: "00000000-0000-4000-8000-000000000201", BranchID: branch, ResourceID: in.ResourceID, Period: in.Period, Status: "open"}, nil
}
func (f *routeWorksFake) ResolveClarification(_ context.Context, branch, _, id string, in operations.ResolveClarificationInput) (operations.Clarification, error) {
	return operations.Clarification{ID: id, BranchID: branch, ResourceID: "water", Period: "2026-10", Status: "confirmed_zero", ResolutionNote: in.Note}, nil
}
func (f *routeWorksFake) ResolveClarificationByKey(_ context.Context, branch, _ string, in operations.ResolveClarificationInput) (operations.Clarification, error) {
	return operations.Clarification{ID: "00000000-0000-4000-8000-000000000202", BranchID: branch, ResourceID: in.ResourceID, Period: in.Period, Status: "confirmed_zero", ResolutionNote: in.Note}, nil
}
func (f *routeWorksFake) SyncBranchClarifications(context.Context, string, string) error {
	return nil
}

func TestClarificationsAndLocalWorkRouting(t *testing.T) {
	cleaningType := "cleaning"
	maintType := "maintenance"
	inspectionType := "inspection"
	works := &routeWorksFake{
		items: map[string]operations.Work{
			"00000000-0000-4000-8000-000000000011": {
				ID: "00000000-0000-4000-8000-000000000011", BranchID: "branch-a", WorkType: &cleaningType, Status: "requested", ExecutionScope: "branch",
			},
			"00000000-0000-4000-8000-000000000012": {
				ID: "00000000-0000-4000-8000-000000000012", BranchID: "branch-a", WorkType: &maintType, Status: "assigned", ExecutionScope: "operations",
			},
			"00000000-0000-4000-8000-000000000013": {
				ID: "00000000-0000-4000-8000-000000000013", BranchID: "branch-a", AlertID: "branch-a.water.2026-10", Status: "assigned", ExecutionScope: "operations",
			},
			"00000000-0000-4000-8000-000000000014": {
				ID: "00000000-0000-4000-8000-000000000014", BranchID: "branch-a", WorkType: &inspectionType, Status: "requested", ExecutionScope: "operations",
				Basis: analytics.Alert{ID: "branch-a.water.2026-10", Queue: "clarify_data"},
			},
		},
	}
	reg := &fakeRegistry{
		actors: map[string]registry.Actor{
			"u-emp":  {UserID: "u-emp", Login: "employee", Role: "employee", BranchIDs: []string{"branch-b"}},
			"u-head": {UserID: "u-head", Login: "head", Role: "branch_manager", BranchIDs: []string{"branch-a"}},
			"u-mgr":  {UserID: "u-mgr", Login: "manager", Role: "regional_manager", BranchIDs: []string{"branch-a", "branch-b"}},
			"u-ops":  {UserID: "u-ops", Login: "operations", Role: "operations", BranchIDs: []string{"branch-a", "branch-b"}},
		},
	}
	srv := Server{
		Auth:     fakeAuth{"t-emp": "u-emp", "t-head": "u-head", "t-mgr": "u-mgr", "t-ops": "u-ops"},
		Registry: reg,
		Works:    works,
		Insights: fakeInsights{},
		Usage:    fakeUsage{},
	}
	h := http.NewServeMux()
	srv.Routes(h)

	// Clarifications: manager/head request, employee resolves; reversed roles get 403.
	if res := doReq(h, "POST", "/api/v1/branches/branch-b/clarifications", "t-emp", []byte(`{"resource_id":"water","period":"2026-10"}`), "application/json"); res.Code != 403 {
		t.Fatalf("employee request clarification = %d, want 403", res.Code)
	}
	if res := doReq(h, "POST", "/api/v1/branches/branch-b/clarifications", "t-mgr", []byte(`{"resource_id":"water","period":"2026-10"}`), "application/json"); res.Code != 200 {
		t.Fatalf("manager request clarification = %d %s", res.Code, res.Body.String())
	}
	if res := doReq(h, "POST", "/api/v1/branches/branch-b/clarifications/00000000-0000-4000-8000-000000000201/resolve", "t-mgr", []byte(`{"action":"confirm_zero","note":"ok"}`), "application/json"); res.Code != 403 {
		t.Fatalf("manager resolve clarification = %d, want 403", res.Code)
	}
	if res := doReq(h, "POST", "/api/v1/branches/branch-b/clarifications/00000000-0000-4000-8000-000000000201/resolve", "t-emp", []byte(`{"action":"confirm_zero","note":"Простой"}`), "application/json"); res.Code != 200 {
		t.Fatalf("employee resolve clarification = %d %s", res.Code, res.Body.String())
	}
	if res := doReq(h, "POST", "/api/v1/branches/branch-b/clarifications/resolve", "t-emp", []byte(`{"resource_id":"water","period":"2026-10","action":"confirm_zero","note":"Простой"}`), "application/json"); res.Code != 200 {
		t.Fatalf("employee key resolve = %d %s", res.Code, res.Body.String())
	}

	// Local cleaning can be self-assigned and cancelled by branch_manager without operations.
	if res := doReq(h, "POST", "/api/v1/branches/branch-a/planned-works", "t-head", []byte(`{"title":"Уборка холла","work_type":"cleaning","assignee":"Иванов","due_date":"2026-12-05","contractor_id":""}`), "application/json"); res.Code != 200 {
		t.Fatalf("head plan local cleaning with assignee = %d %s", res.Code, res.Body.String())
	}
	if res := doReq(h, "POST", "/api/v1/branches/branch-a/planned-works", "t-head", []byte(`{"title":"ТО котла","work_type":"maintenance","assignee":"Иванов","due_date":"2026-12-05","contractor_id":""}`), "application/json"); res.Code != 403 {
		t.Fatalf("head plan maintenance with assignee = %d, want 403", res.Code)
	}
	if res := doReq(h, "PATCH", "/api/v1/branches/branch-a/works/00000000-0000-4000-8000-000000000011", "t-head", []byte(`{"assignee":"Сотрудник А","due_date":"2026-12-06"}`), "application/json"); res.Code != 200 {
		t.Fatalf("head assign local cleaning = %d %s", res.Code, res.Body.String())
	}
	if res := doReq(h, "PATCH", "/api/v1/branches/branch-a/works/00000000-0000-4000-8000-000000000012", "t-head", []byte(`{"assignee":"Сотрудник А","due_date":"2026-12-06"}`), "application/json"); res.Code != 403 {
		t.Fatalf("head assign maintenance = %d, want 403", res.Code)
	}
	if res := doReq(h, "PATCH", "/api/v1/branches/branch-a/works/00000000-0000-4000-8000-000000000013", "t-head", []byte(`{"assignee":"Сотрудник А","due_date":"2026-12-06"}`), "application/json"); res.Code != 403 {
		t.Fatalf("head assign alert work = %d, want 403", res.Code)
	}
	escalatedPath := "/api/v1/branches/branch-a/works/00000000-0000-4000-8000-000000000014"
	if res := doReq(h, "PATCH", escalatedPath, "t-head", []byte(`{"assignee":"Сотрудник А","due_date":"2026-12-06"}`), "application/json"); res.Code != 403 {
		t.Fatalf("head assign escalated inspection = %d, want 403", res.Code)
	}
	if res := doReq(h, "POST", escalatedPath+"/transition", "t-head", []byte(`{"from_status":"requested","status":"cancelled","result":"Перенесена"}`), "application/json"); res.Code != 403 {
		t.Fatalf("head cancel escalated inspection = %d, want 403", res.Code)
	}
	if res := doReq(h, "POST", "/api/v1/branches/branch-a/works/00000000-0000-4000-8000-000000000011/transition", "t-head", []byte(`{"from_status":"assigned","status":"cancelled","result":"Перенесена"}`), "application/json"); res.Code != 200 {
		t.Fatalf("head cancel local cleaning = %d %s", res.Code, res.Body.String())
	}
	if res := doReq(h, "POST", "/api/v1/branches/branch-a/works/00000000-0000-4000-8000-000000000012/transition", "t-head", []byte(`{"from_status":"assigned","status":"in_progress","result":""}`), "application/json"); res.Code != 403 {
		t.Fatalf("head transition maintenance = %d, want 403", res.Code)
	}
	if res := doReq(h, "POST", "/api/v1/branches/branch-a/works/00000000-0000-4000-8000-000000000013/transition", "t-head", []byte(`{"from_status":"assigned","status":"in_progress","result":""}`), "application/json"); res.Code != 200 {
		t.Fatalf("head start alert work = %d %s", res.Code, res.Body.String())
	}
	if res := doReq(h, "POST", "/api/v1/branches/branch-a/works/00000000-0000-4000-8000-000000000013/transition", "t-head", []byte(`{"from_status":"in_progress","status":"cancelled","result":"Нет"}`), "application/json"); res.Code != 403 {
		t.Fatalf("head cancel alert work = %d, want 403", res.Code)
	}
}
