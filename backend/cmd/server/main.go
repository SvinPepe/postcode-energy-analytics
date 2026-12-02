package main

import (
	"archive/zip"
	"context"
	"database/sql"
	"errors"
	"fmt"
	fsio "io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/fastschema/fastschema"
	"github.com/fastschema/fastschema/db"
	"github.com/fastschema/fastschema/fs"
	fsjwt "github.com/fastschema/fastschema/pkg/jwt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"postcode.energy/backend/internal/analytics"
	"postcode.energy/backend/internal/api"
	"postcode.energy/backend/internal/assistant"
	"postcode.energy/backend/internal/metering"
	"postcode.energy/backend/internal/migrate"
	"postcode.energy/backend/internal/operations"
	"postcode.energy/backend/internal/registry"
)

type tokenAuth struct{ key string }

func (a tokenAuth) UserID(token string) (string, error) {
	claims, err := fsjwt.ParseAccessToken(token, a.key)
	if err != nil || claims.User == nil || claims.ExpiresAt == nil {
		return "", errors.New("invalid token")
	}
	return claims.User.ID.String(), nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	stateDir := env("STATE_DIR", ".")
	host, port, name, user, pass := env("DB_HOST", "localhost"), env("DB_PORT", "5432"), env("DB_NAME", "energy"), env("DB_USER", "energy"), env("DB_PASS", "energy-local")
	app, err := fastschema.New(&fs.Config{Dir: stateDir, HideResourcesInfo: true, DBConfig: &db.Config{Driver: "pgx", Host: host, Port: port, Name: name, User: user, Pass: pass}})
	if err != nil {
		return err
	}
	defer app.Shutdown()

	uri := url.URL{Scheme: "postgres", Host: host + ":" + port, Path: name, User: url.UserPassword(user, pass), RawQuery: "sslmode=disable"}
	config, err := pgx.ParseConfig(uri.String())
	if err != nil {
		return err
	}
	config.RuntimeParams["search_path"] = "energy,public"
	pool := stdlib.OpenDB(*config)
	defer pool.Close()

	dataDir := env("FIXTURE_DIR", "../data")
	seed, err := os.ReadFile(filepath.Join(dataDir, "water.sql"))
	if err != nil {
		return err
	}
	archive, err := zip.OpenReader(env("REGISTRY_ARCHIVE", "../postcode_energy_synthetic.zip"))
	if err != nil {
		return fmt.Errorf("registry archive: %w", err)
	}
	defer archive.Close()
	if err = bootstrap(ctx, app.DB(), seed, &archive.Reader); err != nil {
		return fmt.Errorf("bootstrap: %w", err)
	}
	if err = prepare(ctx, pool, &archive.Reader); err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	if err = seedNetworkAccounts(ctx, app.DB()); err != nil {
		return fmt.Errorf("network demo accounts: %w", err)
	}
	auth, err := app.HTTPAdaptor()
	if err != nil {
		return err
	}

	reg := registry.Store{DB: pool, PhotoDir: filepath.Join(stateDir, "data", "public", "branches"), RefreshBranch: metering.RefreshBranch}
	usage := metering.Store{DB: pool}
	insights := analytics.Service{Usage: usage, Comparisons: analytics.Database{DB: pool, Usage: usage}, Context: analytics.DBContext{DB: pool}}
	overview := analytics.OverviewService{DB: pool, Directory: reg, Usage: usage, Insights: insights}
	works := operations.Service{DB: pool, Insights: insights, Usage: usage, ClarificationActor: reg.Actor}
	copilot, err := assistant.FromEnv(func(ctx context.Context) (bool, error) { return analytics.ReserveLLMAttempt(ctx, pool) })
	if err != nil {
		return err
	}
	aiRuntime, err := assistant.NewRuntime(filepath.Join(stateDir, "assistant-settings.enc"), app.Key(), copilot, func(ctx context.Context, limit int) (bool, error) {
		return analytics.ReserveLLMAttemptWithLimit(ctx, pool, limit)
	})
	if err != nil {
		return err
	}
	conversations, err := assistant.NewPersistentMemory(filepath.Join(stateDir, "assistant-conversations.enc"), app.Key(), aiRuntime.Policy)
	if err != nil {
		return err
	}
	aiActions, err := assistant.NewActions(filepath.Join(stateDir, "assistant-actions.enc"), app.Key())
	if err != nil {
		return err
	}
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := conversations.Prune(); err != nil {
					log.Printf("assistant history cleanup failed")
				}
				if err := aiActions.Prune(); err != nil {
					log.Printf("assistant action cleanup failed")
				}
			}
		}
	}()
	server := api.Server{
		Fields: reg,
		Auth:   tokenAuth{key: app.Key()}, Registry: reg, Admin: reg, Usage: usage, Tariffs: usage, Meters: usage,
		Insights: insights, Overview: overview, Works: works, Demo: demo{db: pool, seed: seed},
		Efficiency:    analytics.EfficiencyService{DB: pool, ZeroConfirmed: works.ConfirmedZero, RatingPrices: demoRatingPrices()},
		Network:       analytics.NetworkService{DB: pool},
		NetworkTiles:  api.NewNetworkTiles(os.Getenv("YANDEX_MAPS_TILES_KEY"), os.Getenv("YANDEX_MAPS_TILES_REFERER")),
		Assistant:     analytics.NewYandexAssistant(pool, os.Getenv("YANDEX_API_KEY"), os.Getenv("YANDEX_FOLDER_ID")),
		Copilot:       copilot,
		Conversations: conversations,
		AIRuntime:     aiRuntime,
		AIActions:     aiActions,
	}

	mux := http.NewServeMux()
	server.Routes(mux)
	server.MeterPhotoDemoRoutes(mux)
	mux.HandleFunc("POST /api/v1/login", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		r.URL.Path = "/api/auth/local/login"
		r.RequestURI = r.URL.RequestURI()
		auth.ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if pool.PingContext(r.Context()) != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintln(w, "ok")
	})
	mux.Handle("/", staticFiles(env("WEB_DIR", "../frontend/dist")))

	// Assistant policy permits up to 180 seconds, including deterministic fallback.
	srv := http.Server{Addr: ":" + env("PORT", "8080"), Handler: secure(mux), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 190 * time.Second}
	errCh := make(chan error, 1)
	go func() {
		log.Printf("PostCode Energy listening on %s", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

// PrimeVue injects its theme as <style> elements and Leaflet displays tile blobs.
const contentSecurityPolicy = "default-src 'self'; img-src 'self' blob: data:; style-src 'self' 'unsafe-inline'; " +
	"object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

func secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// staticFiles serves the built UI without directory listings.
func staticFiles(dir string) http.Handler {
	files := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
}

// prepare runs after bootstrap on the application pool: module migrations,
// then a rebuild of the stored months from the seeded and imported data.
// It takes the same advisory lock, so parallel starts apply each step once.
func prepare(ctx context.Context, pool *sql.DB, archive fsio.FS) error {
	tx, err := pool.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, migrate.WriteLock); err != nil {
		return err
	}
	if err := migrate.Apply(ctx, tx, slices.Concat(registry.Migrations, metering.Migrations, operations.Migrations)); err != nil {
		return err
	}
	if err := metering.ImportArchive(ctx, tx, archive); err != nil {
		return err
	}
	if err := seedNetwork(ctx, tx); err != nil {
		return fmt.Errorf("network demo: %w", err)
	}
	if err := operations.ImportArchive(ctx, tx, archive); err != nil {
		return err
	}
	if err := metering.RefreshAll(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, demoWorks); err != nil {
		return fmt.Errorf("seed demo works: %w", err)
	}
	return tx.Commit()
}

// demo restores branches А, Б and the three peers for the next reviewer: their
// readings, work orders and stored months. Reading revisions are kept.
type demo struct {
	db   *sql.DB
	seed []byte
}

func (d demo) Reset(ctx context.Context) error {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		migrate.WriteLock,
		"DELETE FROM branch_clarifications WHERE branch_id IN ('branch-a','branch-b','branch-peer-1','branch-peer-2','branch-peer-3')",
		"DELETE FROM work_orders WHERE branch_id IN ('branch-a','branch-b','branch-peer-1','branch-peer-2','branch-peer-3')",
		"DELETE FROM readings WHERE meter_id IN (SELECT meter_id FROM meters WHERE branch_id IN ('branch-a','branch-b','branch-peer-1','branch-peer-2','branch-peer-3'))",
		"DELETE FROM monthly_attendance WHERE branch_id IN ('branch-a','branch-b','branch-peer-1','branch-peer-2','branch-peer-3') AND period IN ('2026-09','2026-10') AND source='synthetic_demo'",
		"DELETE FROM monthly_weather WHERE region_id='77' AND period IN ('2026-09','2026-10') AND source='synthetic_demo'",
		string(d.seed),
		analytics.Demo,
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	if err := metering.RefreshAll(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, demoWorks); err != nil {
		return fmt.Errorf("seed demo works: %w", err)
	}
	return tx.Commit()
}

func bootstrap(ctx context.Context, client db.Client, seed []byte, archive fsio.FS) error {
	tx, err := client.Tx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(ctx, migrate.WriteLock); err != nil {
		return err
	}
	for _, ddl := range []string{"CREATE SCHEMA IF NOT EXISTS energy", "SET LOCAL search_path TO energy, public", registry.Schema, metering.Schema, operations.Schema, analytics.Schema} {
		if _, err := tx.Exec(ctx, ddl); err != nil {
			return err
		}
	}
	if err := registry.ImportArchive(ctx, tx, archive, os.Getenv("ARCHIVE_DEMO_PASSWORD")); err != nil {
		return err
	}
	if err := analytics.ImportArchive(ctx, tx, archive); err != nil {
		return err
	}
	if err := prepareDemoOwners(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, string(seed)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, analytics.Demo); err != nil {
		return err
	}
	for _, acct := range registry.DemoAccounts {
		rows, err := tx.Query(ctx, "SELECT id::text AS user_id FROM public.users WHERE username=$1", acct.Login)
		if err != nil {
			return err
		}
		var userID string
		if len(rows) == 0 {
			user, err := db.Builder[*fs.User](tx).Create(ctx, fs.Map{
				"username": acct.Login, "email": acct.Login + "@postcode.example", "provider": "local",
				"provider_id": acct.Login, "active": true, "password": env("DEMO_PASSWORD", "PostCode-demo1!"),
			})
			if err != nil {
				return err
			}
			userID = user.ID.String()
		} else {
			userID = rows[0].GetString("user_id")
		}
		_, err = tx.Exec(ctx, `INSERT INTO actors (user_id,role,branch_id,region_id)
			VALUES ($1,$2,NULLIF($3,''),NULLIF($4,'')) ON CONFLICT (user_id) DO NOTHING`,
			userID, acct.Role, acct.Branch, acct.Region)
		if err != nil {
			return err
		}
	}
	if err := seedRegionalDemoManagers(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}
