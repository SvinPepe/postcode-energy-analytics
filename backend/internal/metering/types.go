package metering

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"io"

	"postcode.energy/backend/internal/migrate"
)

//go:embed schema.sql
var Schema string

//go:embed migrations/*.sql
var migrationFiles embed.FS

var Migrations = migrate.MustLoad("metering", migrationFiles)

var ErrInvalid = errors.New("некорректные показания")
var ErrConflict = errors.New("на эту дату уже записано другое значение")
var ErrOrder = errors.New("накопительное показание не может уменьшаться")

type Store struct{ DB *sql.DB }
type Key struct {
	BranchID   string `json:"branch_id"`
	ResourceID string `json:"resource_id"`
	Period     string `json:"period"`
}
type Reading struct {
	importUnit string
	MeterID    string `json:"meter_id"`
	Date       string `json:"reading_date"`
	Value      string `json:"value"`
}
type Tariff struct {
	ID          string `json:"tariff_id"`
	Rate        string `json:"rate_rub_per_unit"`
	From        string `json:"valid_from"`
	Until       string `json:"valid_until"`
	Source      string `json:"source"`
	Category    string `json:"consumer_category"`
	IncludesVAT bool   `json:"includes_vat"`
}
type Contribution struct {
	MeterID    string         `json:"meter_id"`
	Readings   []Reading      `json:"readings"`
	Tariffs    []Tariff       `json:"tariffs"`
	Events     []CounterEvent `json:"counter_events,omitempty"`
	Quantity   *string        `json:"quantity"`
	Cost       *string        `json:"cost_rub"`
	Coverage   string         `json:"coverage"`
	CostStatus string         `json:"cost_status"`
}
type Calculation struct {
	Key
	ID         string         `json:"calculation_id"`
	Unit       string         `json:"unit"`
	Quantity   *string        `json:"quantity"`
	Cost       *string        `json:"cost_rub"`
	Coverage   string         `json:"coverage"`
	CostStatus string         `json:"cost_status"`
	Meters     []Contribution `json:"meters"`
}
type Reader interface {
	Calculation(context.Context, Key) (Calculation, error)
}
type Service interface {
	Reader
	Resources(ctx context.Context, branch string) ([]BranchResource, error)
	ImportCSV(ctx context.Context, author, branch string, input io.Reader) (ImportReport, error)
	RecordEvent(ctx context.Context, author, branch string, event CounterEvent) (ImportResult, error)
	Record(ctx context.Context, author, branch string, readings []Reading, replace bool) (ImportResult, error)
	Usage(ctx context.Context, branches []string, resource, period string) ([]MonthlyUsage, error)
	History(ctx context.Context, branch, resource, from, to string) ([]MonthlyUsage, error)
}
type ImportResult struct {
	Inserted  int `json:"inserted"`
	Unchanged int `json:"unchanged"`
	Updated   int `json:"updated"`
}
