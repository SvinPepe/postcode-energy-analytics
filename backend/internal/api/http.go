package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"

	"postcode.energy/backend/internal/analytics"
	"postcode.energy/backend/internal/metering"
	"postcode.energy/backend/internal/operations"
	"postcode.energy/backend/internal/registry"
)

type Authenticator interface {
	UserID(token string) (string, error)
}

type Server struct {
	Auth     Authenticator
	Registry registry.Repository
	Usage    metering.Service
	Insights analytics.Reader
	Works    operations.Manager
}

type handler func(context.Context, registry.Actor, *http.Request) (any, error)
type HTTPError struct {
	Status  int
	Message string
}

func (e HTTPError) Error() string { return e.Message }

func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("write response: %v", err)
	}
}

func failure(w http.ResponseWriter, err error) {
	status, msg := 500, "Внутренняя ошибка сервера"
	var he HTTPError
	var maxErr *http.MaxBytesError
	switch {
	case errors.As(err, &he):
		status, msg = he.Status, he.Message
	case errors.As(err, &maxErr), errors.Is(err, registry.ErrTooLarge):
		status, msg = http.StatusRequestEntityTooLarge, "Превышен допустимый размер запроса"
	case errors.Is(err, registry.ErrUnsupportedMedia):
		status, msg = http.StatusUnsupportedMediaType, err.Error()
	case errors.Is(err, sql.ErrNoRows):
		status, msg = http.StatusNotFound, "Запись не найдена"
	case errors.Is(err, metering.ErrInvalid), errors.Is(err, registry.ErrInvalid):
		status, msg = http.StatusBadRequest, "Проверьте поля запроса"
	case errors.Is(err, metering.ErrConflict):
		status, msg = http.StatusConflict, err.Error()
	default:
		log.Printf("API: %v", err)
	}
	respond(w, status, map[string]string{"message": msg})
}

func (s Server) authorize(w http.ResponseWriter, r *http.Request, action registry.Action, maxBytes int64) (registry.Actor, bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || token == "" {
		failure(w, HTTPError{http.StatusUnauthorized, "Требуется вход"})
		return registry.Actor{}, false
	}
	userID, err := s.Auth.UserID(token)
	if err != nil || userID == "" {
		failure(w, HTTPError{http.StatusUnauthorized, "Сессия недействительна"})
		return registry.Actor{}, false
	}
	actor, err := s.Registry.Actor(r.Context(), userID)
	if errors.Is(err, sql.ErrNoRows) {
		err = HTTPError{http.StatusUnauthorized, "Пользователь недоступен"}
	}
	if err != nil {
		failure(w, err)
		return registry.Actor{}, false
	}
	branch := r.PathValue("branch")
	if !actor.Allows(action, branch) {
		failure(w, HTTPError{http.StatusForbidden, "Нет доступа к действию или отделению"})
		return registry.Actor{}, false
	}
	if branch != "" && actor.Role == "admin" && !slices.Contains(actor.BranchIDs, branch) {
		failure(w, sql.ErrNoRows)
		return registry.Actor{}, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	return actor, true
}

func (s Server) protect(action registry.Action, h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := s.authorize(w, r, action, 2<<20)
		if !ok {
			return
		}
		result, err := h(r.Context(), actor, r)
		if err != nil {
			failure(w, err)
			return
		}
		respond(w, http.StatusOK, result)
	}
}

func decode(r *http.Request, out any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return err
		}
		return metering.ErrInvalid
	}
	if err := d.Decode(new(any)); err != io.EOF {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return err
		}
		return metering.ErrInvalid
	}
	return nil
}

func queryKey(r *http.Request) metering.Key {
	return metering.Key{BranchID: r.PathValue("branch"), ResourceID: r.URL.Query().Get("resource_id"), Period: r.URL.Query().Get("period")}
}

func (s Server) Routes(mux *http.ServeMux) {
	const root = "/api/v1"
	const branch = root + "/branches/{branch}"
	mux.HandleFunc("GET "+root+"/me", s.protect(registry.Read, func(_ context.Context, a registry.Actor, _ *http.Request) (any, error) { return a, nil }))
	mux.HandleFunc("GET "+root+"/branches", s.protect(registry.Read, func(ctx context.Context, a registry.Actor, _ *http.Request) (any, error) {
		return s.Registry.Branches(ctx, a.BranchIDs)
	}))
	mux.HandleFunc("GET "+branch, s.protect(registry.Read, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		return s.Registry.Branch(ctx, r.PathValue("branch"))
	}))
	mux.HandleFunc("GET "+branch+"/photos", s.protect(registry.Read, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		return s.Registry.ListPhotos(ctx, r.PathValue("branch"))
	}))
	mux.HandleFunc("POST "+branch+"/photos", s.uploadPhoto)
	mux.HandleFunc("GET "+branch+"/photos/{photo}", s.getPhoto)
	mux.HandleFunc("DELETE "+branch+"/photos/{photo}", s.deletePhoto)
	mux.HandleFunc("GET "+branch+"/calculation", s.protect(registry.Read, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		return s.Usage.Calculation(ctx, queryKey(r))
	}))
	mux.HandleFunc("GET "+branch+"/alerts", s.protect(registry.Read, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		return s.Insights.Alerts(ctx, queryKey(r))
	}))
	mux.HandleFunc("PUT "+branch+"/reading", s.protect(registry.Record, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		var input metering.Reading
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return s.Usage.Record(ctx, r.PathValue("branch"), []metering.Reading{input}, true)
	}))
	mux.HandleFunc("POST "+branch+"/readings/import", s.protect(registry.Record, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		records, err := metering.ParseCSV(r.Body, r.PathValue("branch"))
		if err != nil {
			return nil, err
		}
		return s.Usage.Record(ctx, r.PathValue("branch"), records, false)
	}))
	mux.HandleFunc("GET "+branch+"/works", s.protect(registry.Read, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		return s.Works.List(ctx, r.PathValue("branch"))
	}))
	mux.HandleFunc("GET "+branch+"/works/{work}", s.protect(registry.Read, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		return s.Works.Get(ctx, r.PathValue("branch"), r.PathValue("work"))
	}))
	mux.HandleFunc("POST "+branch+"/works", s.protect(registry.Request, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		var input struct {
			Alert    string `json:"alert_id"`
			Resource string `json:"resource_id"`
			Period   string `json:"period"`
		}
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return s.Works.Request(ctx, metering.Key{BranchID: r.PathValue("branch"), ResourceID: input.Resource, Period: input.Period}, input.Alert)
	}))
	mux.HandleFunc("PATCH "+branch+"/works/{work}", s.protect(registry.Assign, func(ctx context.Context, _ registry.Actor, r *http.Request) (any, error) {
		var input struct {
			Assignee string `json:"assignee"`
			Date     string `json:"due_date"`
		}
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return s.Works.Assign(ctx, r.PathValue("branch"), r.PathValue("work"), input.Assignee, input.Date)
	}))
}

func (s Server) uploadPhoto(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authorize(w, r, registry.PhotoWrite, registry.MaxPhotoBytes+(1<<20)); !ok {
		return
	}
	if err := r.ParseMultipartForm(registry.MaxPhotoBytes); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			failure(w, err)
			return
		}
		failure(w, registry.ErrInvalid)
		return
	}
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		failure(w, registry.ErrInvalid)
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, registry.MaxPhotoBytes+1))
	if err != nil {
		failure(w, err)
		return
	}
	photo, err := s.Registry.SavePhoto(r.Context(), r.PathValue("branch"), header.Filename, data)
	if err != nil {
		failure(w, err)
		return
	}
	respond(w, http.StatusCreated, photo)
}

func (s Server) getPhoto(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authorize(w, r, registry.Read, 2<<20); !ok {
		return
	}
	photo, data, err := s.Registry.GetPhoto(r.Context(), r.PathValue("branch"), r.PathValue("photo"))
	if err != nil {
		failure(w, err)
		return
	}
	w.Header().Set("Content-Type", photo.ContentType)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(data); err != nil {
		log.Printf("write photo response: %v", err)
	}
}

func (s Server) deletePhoto(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authorize(w, r, registry.PhotoWrite, 2<<20); !ok {
		return
	}
	if err := s.Registry.DeletePhoto(r.Context(), r.PathValue("branch"), r.PathValue("photo")); err != nil {
		failure(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}
