package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"postcode.energy/backend/internal/registry"
)

const (
	yandexTileEndpoint = "https://tiles.api-maps.yandex.ru/v1/tiles/"
	maxTileZoom        = 20
	maxTileBytes       = 1 << 20
)

type NetworkTiles struct {
	key      string
	referer  string
	endpoint string
	client   *http.Client
	limiter  *rate.Limiter
}

func NewNetworkTiles(key, referer string) *NetworkTiles {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil
	}
	return &NetworkTiles{
		key:      key,
		referer:  strings.TrimSpace(referer),
		endpoint: yandexTileEndpoint,
		client: &http.Client{
			Timeout: 4 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		// Keep the combined steady rate and burst within the provider's 30 RPS.
		limiter: rate.NewLimiter(25, 5),
	}
}

func (s Server) networkTile(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authorize(w, r, registry.Read, 0); !ok {
		return
	}
	z, zOK := tileCoordinate(r.PathValue("z"), maxTileZoom+1)
	x, xOK := tileCoordinate(r.PathValue("x"), 1<<z)
	y, yOK := tileCoordinate(r.PathValue("y"), 1<<z)
	if !zOK || !xOK || !yOK {
		failure(w, HTTPError{http.StatusBadRequest, "Некорректные координаты тайла"})
		return
	}
	if s.NetworkTiles == nil {
		failure(w, HTTPError{http.StatusServiceUnavailable, "Подложка карты не настроена"})
		return
	}
	tile, err := s.NetworkTiles.fetch(r.Context(), z, x, y)
	if err != nil {
		failure(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(tile)
}

func tileCoordinate(raw string, limit int) (int, bool) {
	n, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || n >= uint64(limit) {
		return 0, false
	}
	return int(n), true
}

func (tiles *NetworkTiles) fetch(ctx context.Context, z, x, y int) ([]byte, error) {
	queue, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := tiles.limiter.Wait(queue); err != nil {
		return nil, HTTPError{http.StatusTooManyRequests, "Слишком много запросов к подложке карты"}
	}

	query := url.Values{
		"apikey": {tiles.key}, "lang": {"ru_RU"}, "l": {"map"}, "projection": {"web_mercator"},
		"z": {strconv.Itoa(z)}, "x": {strconv.Itoa(x)}, "y": {strconv.Itoa(y)},
	}
	unavailable := HTTPError{http.StatusBadGateway, "Сервис подложки карты недоступен"}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, tiles.endpoint+"?"+query.Encode(), nil)
	if err != nil {
		return nil, unavailable
	}
	if tiles.referer != "" {
		req.Header.Set("Referer", tiles.referer)
	}
	res, err := tiles.client.Do(req)
	if err != nil {
		return nil, tileUpstreamError(err, unavailable)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusTooManyRequests {
		return nil, HTTPError{http.StatusTooManyRequests, "Сервис подложки ограничил частоту запросов"}
	}
	if res.StatusCode != http.StatusOK {
		return nil, unavailable
	}
	tile, err := io.ReadAll(io.LimitReader(res.Body, maxTileBytes+1))
	if err != nil {
		return nil, tileUpstreamError(err, unavailable)
	}
	if len(tile) > maxTileBytes || http.DetectContentType(tile) != "image/png" {
		return nil, unavailable
	}
	return tile, nil
}

func tileUpstreamError(err error, unavailable HTTPError) HTTPError {
	if errors.Is(err, context.DeadlineExceeded) {
		return HTTPError{http.StatusGatewayTimeout, "Сервис подложки карты не ответил вовремя"}
	}
	// Transport errors may contain the upstream URL with the API key.
	return unavailable
}
