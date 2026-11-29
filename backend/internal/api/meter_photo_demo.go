package api

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"postcode.energy/backend/internal/metering"
	"postcode.energy/backend/internal/registry"
)

const (
	meterPhotoLimit = 12 << 20
	meterPhotoTTL   = 10 * time.Minute
)

var expiredMeterPhoto = HTTPError{http.StatusGone, "Ссылка истекла. Откройте новый QR-код в кабинете."}

type meterPhotoDraft struct {
	metering.Reading
	Unit string `json:"unit"`
}

type meterPhotoTicket struct {
	owner, branch string
	expiresAt     time.Time
	readyAt       time.Time
	draft         meterPhotoDraft
}

func (t meterPhotoTicket) snapshot(now time.Time) map[string]any {
	result := map[string]any{"state": "waiting", "expires_at": t.expiresAt}
	if !t.readyAt.IsZero() {
		result["state"] = "processing"
		if !now.Before(t.readyAt) {
			result["state"] = "ready"
			result["reading"] = t.draft
		}
	}
	return result
}

// MeterPhotoDemoRoutes provides a short-lived handoff for the demo. Images are
// streamed through the server. The returned draft is derived from fixture data.
func (s Server) MeterPhotoDemoRoutes(mux *http.ServeMux) {
	const desktop = "/demo/meter-photo/branches/{branch}"
	const capture = "/demo/meter-photo/capture"
	var mu sync.Mutex
	tickets := make(map[string]meterPhotoTicket)

	mux.HandleFunc("POST "+desktop, s.protectStatus(registry.Record, http.StatusCreated, func(ctx context.Context, actor registry.Actor, r *http.Request) (any, error) {
		var input struct {
			MeterID  string `json:"meter_id"`
			Resource string `json:"resource_id"`
			Period   string `json:"period"`
		}
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		month, err := time.Parse("2006-01", input.Period)
		if err != nil || input.MeterID == "" || input.Resource == "" {
			return nil, metering.ErrInvalid
		}
		branch := r.PathValue("branch")
		calc, err := s.Usage.Calculation(ctx, metering.Key{BranchID: branch, ResourceID: input.Resource, Period: input.Period})
		if err != nil {
			return nil, err
		}
		var draft meterPhotoDraft
		for _, meter := range calc.Meters {
			if meter.MeterID != input.MeterID {
				continue
			}
			reading := metering.Reading{MeterID: meter.MeterID, Date: month.AddDate(0, 1, -1).Format(time.DateOnly), Value: "123.45"}
			for _, recorded := range meter.Readings {
				if strings.HasPrefix(recorded.Date, input.Period+"-") {
					reading = recorded
				}
			}
			draft = meterPhotoDraft{Reading: reading, Unit: calc.Unit}
			break
		}
		if draft.MeterID == "" {
			return nil, metering.ErrInvalid
		}

		var raw [24]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return nil, err
		}
		id := base64.RawURLEncoding.EncodeToString(raw[:])
		now := time.Now()
		mu.Lock()
		defer mu.Unlock()
		for key, ticket := range tickets {
			if !now.Before(ticket.expiresAt) {
				delete(tickets, key)
			}
		}
		if len(tickets) >= 128 {
			return nil, HTTPError{http.StatusTooManyRequests, "Слишком много активных ссылок. Попробуйте через несколько минут."}
		}
		ticket := meterPhotoTicket{owner: actor.UserID, branch: branch, expiresAt: now.Add(meterPhotoTTL), draft: draft}
		tickets[id] = ticket
		result := ticket.snapshot(now)
		result["ticket"] = id
		return result, nil
	}))

	mux.HandleFunc("GET "+desktop+"/{ticket}", s.protect(registry.Record, func(_ context.Context, actor registry.Actor, r *http.Request) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		ticket := tickets[r.PathValue("ticket")]
		now := time.Now()
		if ticket.owner != actor.UserID || ticket.branch != r.PathValue("branch") || !now.Before(ticket.expiresAt) {
			return nil, expiredMeterPhoto
		}
		return ticket.snapshot(now), nil
	}))

	mobile := func(w http.ResponseWriter, r *http.Request) {
		id, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		mu.Lock()
		ticket := tickets[id]
		mu.Unlock()
		now := time.Now()
		if !now.Before(ticket.expiresAt) {
			failure(w, expiredMeterPhoto)
			return
		}
		if r.Method != http.MethodPost || !ticket.readyAt.IsZero() {
			respond(w, http.StatusOK, ticket.snapshot(now))
			return
		}
		if err := receiveMeterPhoto(w, r); err != nil {
			failure(w, err)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		now = time.Now()
		ticket = tickets[id]
		if !now.Before(ticket.expiresAt) {
			failure(w, expiredMeterPhoto)
			return
		}
		if ticket.readyAt.IsZero() {
			ticket.readyAt = now.Add(1500 * time.Millisecond)
			tickets[id] = ticket
		}
		respond(w, http.StatusAccepted, ticket.snapshot(now))
	}
	mux.HandleFunc("GET "+capture, mobile)
	mux.HandleFunc("POST "+capture, mobile)
}

func receiveMeterPhoto(w http.ResponseWriter, r *http.Request) error {
	body := bufio.NewReader(http.MaxBytesReader(w, r.Body, meterPhotoLimit))
	first, err := body.Peek(512)
	if err != nil && err != io.EOF {
		return err
	}
	switch http.DetectContentType(first) {
	case "image/jpeg", "image/png", "image/webp":
	default:
		if len(first) < 12 || string(first[4:8]) != "ftyp" || !strings.Contains(" heic heix hevc hevx mif1 msf1 ", " "+string(first[8:12])+" ") {
			return HTTPError{http.StatusUnsupportedMediaType, "Выберите фото в формате JPEG, PNG, WebP или HEIC."}
		}
	}
	_, err = io.Copy(io.Discard, body)
	return err
}
