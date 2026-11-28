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
	"postcode.energy/backend/internal/metering"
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
	benchmarks, err := os.ReadFile(filepath.Join(dataDir, "comparisons.json"))
	if err != nil {
		return err
	}
	reference, err := analytics.LoadBenchmarks(benchmarks)
	if err != nil {
		return err
	}
	archive, err := zip.OpenReader(env("REGISTRY_ARCHIVE", "../postcode_energy_synthetic.zip"))
	if err != nil {
		return fmt.Errorf("registry archive: %w", err)
	}
	defer archive.Close()
	if err = bootstrap(ctx, pool, app, seed, &archive.Reader); err != nil {
		return fmt.Errorf("bootstrap: %w", err)
	}
	auth, err := app.HTTPAdaptor()
	if err != nil {
		return err
	}

	reg := registry.Store{DB: pool, PhotoDir: filepath.Join(stateDir, "data", "public", "branches")}
	usage := metering.Store{DB: pool}
	insights := analytics.Service{Usage: usage, Benchmarks: reference}
	works := operations.Service{DB: pool, Insights: insights}
	server := api.Server{Auth: tokenAuth{key: app.Key()}, Registry: reg, Usage: usage, Insights: insights, Works: works}

	mux := http.NewServeMux()
	server.Routes(mux)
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
	mux.Handle("/api/", http.NotFoundHandler())
	mux.Handle("/", http.FileServer(http.Dir(env("WEB_DIR", "../frontend/dist"))))

	srv := http.Server{Addr: ":" + env("PORT", "8080"), Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 30 * time.Second}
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

func bootstrap(ctx context.Context, pool *sql.DB, app *fastschema.App, seed []byte, archive fsio.FS) error {
	tx, err := pool.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(763215)"); err != nil {
		return err
	}
	// FastSchema creates users on its own connection. Finish those writes before
	// creating the foreign key from actors, which takes a lock on users.
	accountIDs := make(map[string]string)
	for _, acct := range registry.DemoAccounts {
		var userID string
		err := tx.QueryRowContext(ctx, "SELECT id::text FROM public.users WHERE username=$1", acct.Login).Scan(&userID)
		if errors.Is(err, sql.ErrNoRows) {
			u, createErr := db.Builder[*fs.User](app.DB()).Create(ctx, fs.Map{"username": acct.Login, "email": acct.Login + "@postcode.example", "provider": "local", "provider_id": acct.Login, "active": true, "password": env("DEMO_PASSWORD", "PostCode-demo1!")})
			if createErr != nil {
				return createErr
			}
			userID = u.ID.String()
		} else if err != nil {
			return err
		}
		accountIDs[acct.Login] = userID
	}
	for _, ddl := range []string{"CREATE SCHEMA IF NOT EXISTS energy", registry.Schema, metering.Schema, operations.Schema} {
		if _, err := tx.ExecContext(ctx, ddl); err != nil {
			return err
		}
	}
	if err := registry.ImportBranches(ctx, tx, archive); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, string(seed)); err != nil {
		return err
	}
	for _, acct := range registry.DemoAccounts {
		_, err = tx.ExecContext(ctx, `INSERT INTO actors(user_id,role,branch_id,region_id) VALUES($1,$2,NULLIF($3,''),NULLIF($4,'')) ON CONFLICT DO NOTHING`, accountIDs[acct.Login], acct.Role, acct.Branch, acct.Region)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
