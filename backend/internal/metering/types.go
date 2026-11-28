package metering

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
)

//go:embed schema.sql
var Schema string

var ErrInvalid = errors.New("некорректные показания")
var ErrConflict = errors.New("на эту дату уже записано другое значение")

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
	MeterID    string    `json:"meter_id"`
	Readings   []Reading `json:"readings"`
	Tariffs    []Tariff  `json:"tariffs"`
	Quantity   *string   `json:"quantity"`
	Cost       *string   `json:"cost_rub"`
	Coverage   string    `json:"coverage"`
	CostStatus string    `json:"cost_status"`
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
	Record(context.Context, string, []Reading, bool) (ImportResult, error)
}
type ImportResult struct {
	Inserted  int `json:"inserted"`
	Unchanged int `json:"unchanged"`
	Updated   int `json:"updated"`
}
