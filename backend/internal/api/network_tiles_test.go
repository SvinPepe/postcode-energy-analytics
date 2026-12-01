package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/time/rate"
	"postcode.energy/backend/internal/analytics"
	"postcode.energy/backend/internal/registry"
)

func testNetworkTilesMux(tiles *NetworkTiles) http.Handler {
	s := Server{
		Auth: fakeAuth{"employee-token": "employee-id"},
		Registry: &fakeRegistry{actors: map[string]registry.Actor{
			"employee-id": {UserID: "employee-id", Role: "employee", BranchIDs: []string{"branch-b"}},
		}},
		Network:      analytics.NetworkService{},
		NetworkTiles: tiles,
	}
	mux := http.NewServeMux()
	s.Routes(mux)
	return mux
}

func TestNetworkTileAccessAndCoordinates(t *testing.T) {
	mux := testNetworkTilesMux(nil)
	for _, test := range []struct {
		name, coords, token string
		status              int
	}{
		{"anonymous", "2/1/1", "", 401},
		{"unknown user", "2/1/1", "bad-token", 401},
		{"non-numeric zoom", "a/0/0", "employee-token", 400},
		{"zoom overflow", "21/0/0", "employee-token", 400},
		{"x at limit", "2/4/1", "employee-token", 400},
		{"y at limit", "2/1/4", "employee-token", 400},
		{"negative x", "2/-1/1", "employee-token", 400},
		{"zoom zero", "0/0/0", "employee-token", 503},
		{"max valid coordinates", "20/1048575/1048575", "employee-token", 503},
	} {
		t.Run(test.name, func(t *testing.T) {
			res := doReq(mux, "GET", "/api/v1/analytics/network/tiles/"+test.coords, test.token, nil, "")
			if res.Code != test.status {
				t.Fatalf("tile status = %d, want %d (%s)", res.Code, test.status, res.Body)
			}
		})
	}
}

func TestNetworkTileProvider(t *testing.T) {
	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13, 'I', 'H', 'D', 'R'}
	for _, test := range []struct {
		name     string
		status   int
		upstream func(http.ResponseWriter, *http.Request)
	}{
		{"image", 200, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(png) }},
		{"invalid image", 502, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("not PNG")) }},
		{"provider quota", 429, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(429) }},
		{"provider denied", 502, func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "test-key", 403) }},
		{"timeout", 504, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }},
		{"local quota", 429, func(http.ResponseWriter, *http.Request) { t.Error("local quota contacted the provider") }},
	} {
		t.Run(test.name, func(t *testing.T) {
			const referer = "https://maps.example.invalid/"
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				for key, want := range map[string]string{
					"apikey": "test-key", "lang": "ru_RU", "l": "map", "projection": "web_mercator", "z": "3", "x": "5", "y": "2",
				} {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("provider query %s = %q, want %q", key, got, want)
					}
				}
				if r.Referer() != referer || r.Header.Get("Authorization") != "" {
					t.Error("wrong provider referer or app authorization forwarded")
				}
				test.upstream(w, r)
			}))
			defer provider.Close()
			tiles := NewNetworkTiles("test-key", referer)
			tiles.endpoint = provider.URL
			if test.name == "timeout" {
				tiles.client.Timeout = 40 * time.Millisecond
			}
			if test.name == "local quota" {
				tiles.limiter = rate.NewLimiter(0, 0)
			}
			res := doReq(testNetworkTilesMux(tiles), "GET", "/api/v1/analytics/network/tiles/3/5/2", "employee-token", nil, "")
			if res.Code != test.status || strings.Contains(res.Body.String(), "test-key") {
				t.Fatalf("tile status = %d, want %d, body = %q", res.Code, test.status, res.Body)
			}
			if test.status == 200 && (res.Header().Get("Content-Type") != "image/png" || res.Header().Get("Cache-Control") != "no-store" || !bytes.Equal(res.Body.Bytes(), png)) {
				t.Fatalf("unexpected tile response: headers %v, body %q", res.Header(), res.Body)
			}
		})
	}
}
