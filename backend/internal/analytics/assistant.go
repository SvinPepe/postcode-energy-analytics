package analytics

import (
	"context"
	"database/sql"
	"errors"
	"log"
)

const llmDailyLimit = 100

// ReserveLLMAttempt shares the daily budget with the scoped assistant tool loop.
func ReserveLLMAttempt(ctx context.Context, db *sql.DB) (bool, error) {
	return reserveLLMAttempt(ctx, db)
}

type Recommendation struct {
	Answer string `json:"answer"`
	Source string `json:"source"`
}

// Assistant returns the card's recommendation when a model call is unavailable.
// Its zero value supports installations without provider credentials.
type Assistant struct {
	Reserve  func(context.Context) (bool, error)
	Generate func(context.Context, Alert, string) (string, error)
}

func (a Assistant) Recommend(ctx context.Context, card Alert, question string) Recommendation {
	rules := Recommendation{Answer: card.Recommendation, Source: "rules"}
	if a.Generate == nil || a.Reserve == nil {
		return rules
	}
	reserved, err := a.Reserve(ctx)
	if err != nil {
		log.Printf("LLM reservation: %v", err)
		return rules
	}
	if !reserved {
		return rules
	}
	answer, err := a.Generate(ctx, card, question)
	if err != nil {
		log.Printf("LLM recommendation: %v", err)
		return rules
	}
	return Recommendation{Answer: answer, Source: "llm"}
}

// A request may be billed even if the client times out, so its slot is spent
// as soon as a provider call is reserved.
func reserveLLMAttempt(ctx context.Context, db *sql.DB) (bool, error) {
	return ReserveLLMAttemptWithLimit(ctx, db, llmDailyLimit)
}
func ReserveLLMAttemptWithLimit(ctx context.Context, db *sql.DB, limit int) (bool, error) {
	var attempts int
	err := db.QueryRowContext(ctx, `
		INSERT INTO llm_daily_usage AS usage (day, attempts)
		VALUES ((CURRENT_TIMESTAMP AT TIME ZONE 'Europe/Moscow')::date, 1)
		ON CONFLICT (day) DO UPDATE SET attempts = usage.attempts + 1
		WHERE usage.attempts < $1
		RETURNING attempts`, limit).Scan(&attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}
