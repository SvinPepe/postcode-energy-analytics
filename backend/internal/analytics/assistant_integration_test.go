package analytics

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

func TestLLMDailyLimitPostgres(t *testing.T) {
	if os.Getenv("ANALYTICS_DB_TEST") != "1" {
		t.Skip("set ANALYTICS_DB_TEST=1 with PG* connection settings")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	config, err := pgx.ParseConfig("")
	if err != nil {
		t.Fatal(err)
	}
	db := stdlib.OpenDB(*config)
	defer db.Close()
	schema := "llm_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := db.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := db.ExecContext(cleanupCtx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	config.RuntimeParams["search_path"] = schema
	appDB := stdlib.OpenDB(*config)
	defer appDB.Close()
	for _, stmt := range []string{
		"CREATE TABLE branches (branch_id text PRIMARY KEY)",
		Schema,
		"INSERT INTO llm_daily_usage VALUES ((CURRENT_TIMESTAMP AT TIME ZONE 'Europe/Moscow')::date - 1, 100)",
	} {
		if _, err := appDB.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := reserveLLMAttempt(ctx, appDB); !ok || err != nil {
		t.Fatalf("first attempt after yesterday ran out: %v, %v", ok, err)
	}
	if _, err := appDB.ExecContext(ctx, "UPDATE llm_daily_usage SET attempts = $1 WHERE day = (CURRENT_TIMESTAMP AT TIME ZONE 'Europe/Moscow')::date", llmDailyLimit-1); err != nil {
		t.Fatal(err)
	}
	type reservation struct {
		ok  bool
		err error
	}
	const callers = 10
	results := make(chan reservation, callers)
	for range callers {
		go func() {
			ok, err := reserveLLMAttempt(ctx, appDB)
			results <- reservation{ok, err}
		}()
	}
	var allowed int
	for range callers {
		result := <-results
		if result.err != nil {
			t.Error(result.err)
		}
		if result.ok {
			allowed++
		}
	}
	if allowed != 1 {
		t.Fatalf("allowed %d calls for the last slot", allowed)
	}
	reopened := stdlib.OpenDB(*config)
	defer reopened.Close()
	if ok, err := reserveLLMAttempt(ctx, reopened); ok || err != nil {
		t.Fatalf("the limit did not survive a new connection: %v, %v", ok, err)
	}
}
