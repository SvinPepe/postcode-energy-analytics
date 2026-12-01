package operations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"postcode.energy/backend/internal/analytics"
	"postcode.energy/backend/internal/metering"
	"postcode.energy/backend/internal/registry"
)

type Clarification struct {
	ID              string  `json:"clarification_id"`
	BranchID        string  `json:"branch_id"`
	ResourceID      string  `json:"resource_id"`
	Period          string  `json:"period"`
	AlertID         string  `json:"alert_id"`
	SourceQueue     string  `json:"source_queue"`
	ReasonCode      string  `json:"reason_code"`
	CalculationID   string  `json:"calculation_id"`
	Prompt          string  `json:"prompt"`
	Status          string  `json:"status"`
	ResolutionNote  string  `json:"resolution_note"`
	RequestedAt     string  `json:"requested_at"`
	ResolvedAt      *string `json:"resolved_at"`
	EscalatedWorkID *string `json:"escalated_work_id"`
	requestedBy     string
}

type ClarifyInput struct {
	ResourceID string `json:"resource_id"`
	Period     string `json:"period"`
	Prompt     string `json:"prompt"`
}

type ResolveClarificationInput struct {
	ResourceID string `json:"resource_id"`
	Period     string `json:"period"`
	Action     string `json:"action"`
	Note       string `json:"note"`
	WorkType   string `json:"work_type"`
}

type Clarifier interface {
	ListClarifications(context.Context, string) ([]Clarification, error)
	ListBranchClarifications(context.Context, []string) ([]Clarification, error)
	RequestClarification(context.Context, string, string, ClarifyInput) (Clarification, error)
	ResolveClarification(context.Context, string, string, string, ResolveClarificationInput) (Clarification, error)
	ResolveClarificationByKey(context.Context, string, string, ResolveClarificationInput) (Clarification, error)
	SyncBranchClarifications(context.Context, string, string) error
}

const clarificationColumns = `clarification_id,branch_id,resource_id,period,alert_id,source_queue,reason_code,calculation_id,prompt,status,resolution_note,to_char(requested_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),to_char(resolved_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),escalated_work_id,COALESCE(requested_by::text,'')`

const clarificationByKey = "SELECT " + clarificationColumns + " FROM branch_clarifications WHERE branch_id=$1 AND resource_id=$2 AND period=$3"

func scanClarification(row interface{ Scan(...any) error }) (Clarification, error) {
	var c Clarification
	err := row.Scan(
		&c.ID, &c.BranchID, &c.ResourceID, &c.Period, &c.AlertID, &c.SourceQueue,
		&c.ReasonCode, &c.CalculationID, &c.Prompt, &c.Status, &c.ResolutionNote,
		&c.RequestedAt, &c.ResolvedAt, &c.EscalatedWorkID, &c.requestedBy,
	)
	return c, err
}

func collectClarifications(rows *sql.Rows) ([]Clarification, error) {
	defer rows.Close()
	list := []Clarification{}
	for rows.Next() {
		c, err := scanClarification(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

func (s Service) ListClarifications(ctx context.Context, branch string) ([]Clarification, error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT "+clarificationColumns+" FROM branch_clarifications WHERE branch_id=$1 ORDER BY (status='open') DESC, period DESC, resource_id", branch)
	if err != nil {
		return nil, err
	}
	return collectClarifications(rows)
}

func (s Service) ConfirmedZero(ctx context.Context, branch, resource, period, calculationID string) (bool, error) {
	var confirmed bool
	err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM branch_clarifications
		WHERE branch_id=$1 AND resource_id=$2 AND period=$3 AND calculation_id=$4 AND status='confirmed_zero')`,
		branch, resource, period, calculationID).Scan(&confirmed)
	return confirmed, err
}

func (s Service) ListBranchClarifications(ctx context.Context, branches []string) ([]Clarification, error) {
	if len(branches) == 0 {
		return []Clarification{}, nil
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT "+clarificationColumns+" FROM branch_clarifications WHERE branch_id=ANY($1) ORDER BY (status='open') DESC, period DESC, branch_id, resource_id", branches)
	if err != nil {
		return nil, err
	}
	return collectClarifications(rows)
}

func (s Service) alertForClarification(ctx context.Context, key metering.Key) (analytics.Alert, bool, error) {
	if key.BranchID == "" || key.ResourceID == "" || key.Period == "" {
		return analytics.Alert{}, false, metering.ErrInvalid
	}
	alerts, err := s.Insights.Alerts(ctx, key)
	if err != nil {
		return analytics.Alert{}, false, err
	}
	for _, a := range alerts {
		if a.Queue == "clarify_data" || a.Queue == "check_consumption" {
			return a, true, nil
		}
	}
	return analytics.Alert{}, false, nil
}

func (s Service) beginClarificationUpdate(ctx context.Context, key metering.Key) (*sql.Tx, error) {
	if key.BranchID == "" || key.ResourceID == "" || key.Period == "" {
		return nil, metering.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	// Serialize updates even when the first clarification for the key is created.
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "branch_clarifications:"+analytics.AlertID(key)); err != nil {
		tx.Rollback()
		return nil, err
	}
	return tx, nil
}

func (s Service) RequestClarification(ctx context.Context, branch, actorID string, in ClarifyInput) (Clarification, error) {
	in.Prompt = strings.TrimSpace(in.Prompt)
	if utf8.RuneCountInString(in.Prompt) > 500 {
		return Clarification{}, metering.ErrInvalid
	}
	key := metering.Key{BranchID: branch, ResourceID: strings.TrimSpace(in.ResourceID), Period: strings.TrimSpace(in.Period)}
	tx, err := s.beginClarificationUpdate(ctx, key)
	if err != nil {
		return Clarification{}, err
	}
	defer tx.Rollback()

	alert, found, err := s.alertForClarification(ctx, key)
	if err != nil {
		return Clarification{}, err
	}
	if !found {
		return Clarification{}, metering.ErrInvalid
	}
	reason := alert.ReasonCode
	if reason == "" && alert.Queue == "check_consumption" {
		reason = "consumption_growth"
	}
	prompt := in.Prompt
	if prompt == "" {
		prompt = alert.Recommendation
	}
	existing, err := scanClarification(tx.QueryRowContext(ctx, clarificationByKey, key.BranchID, key.ResourceID, key.Period))
	if err == nil && existing.Status == "open" && existing.CalculationID == alert.CalculationID && existing.SourceQueue == alert.Queue && existing.requestedBy == actorID && in.Prompt == "" {
		return existing, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Clarification{}, err
	}
	c, err := scanClarification(tx.QueryRowContext(ctx, `INSERT INTO branch_clarifications(
	clarification_id, branch_id, resource_id, period, alert_id, source_queue, reason_code, calculation_id, prompt, status, resolution_note, requested_by, requested_at, resolved_by, resolved_at, escalated_work_id
) VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, $6, $7, $8, 'open', '', NULLIF($9,'')::uuid, now(), NULL, NULL, NULL)
ON CONFLICT (branch_id, resource_id, period) DO UPDATE SET
	alert_id = excluded.alert_id,
	source_queue = excluded.source_queue,
	reason_code = excluded.reason_code,
	calculation_id = excluded.calculation_id,
	prompt = excluded.prompt,
	status = 'open',
	resolution_note = '',
	requested_by = excluded.requested_by,
	requested_at = now(),
	resolved_by = NULL,
	resolved_at = NULL
RETURNING `+clarificationColumns,
		key.BranchID, key.ResourceID, key.Period, alert.ID, alert.Queue, reason, alert.CalculationID, prompt, actorID))
	if err != nil {
		return Clarification{}, err
	}
	return c, tx.Commit()
}

func validateResolveInput(in *ResolveClarificationInput) error {
	in.Note = strings.TrimSpace(in.Note)
	in.WorkType = strings.TrimSpace(in.WorkType)
	if utf8.RuneCountInString(in.Note) > 1000 {
		return metering.ErrInvalid
	}
	switch in.Action {
	case "confirm_zero", "confirm_context", "reading_updated", "escalate":
	default:
		return metering.ErrInvalid
	}
	if (in.Action == "confirm_zero" || in.Action == "confirm_context") && in.Note == "" {
		return metering.ErrInvalid
	}
	return nil
}

func (s Service) ResolveClarification(ctx context.Context, branch, actorID, id string, in ResolveClarificationInput) (Clarification, error) {
	parsedID, err := uuid.Parse(id)
	if err != nil {
		return Clarification{}, metering.ErrInvalid
	}
	id = parsedID.String()
	if err := validateResolveInput(&in); err != nil {
		return Clarification{}, err
	}
	var key metering.Key
	key.BranchID = branch
	err = s.DB.QueryRowContext(ctx, "SELECT resource_id,period FROM branch_clarifications WHERE branch_id=$1 AND clarification_id=$2::uuid", branch, id).Scan(&key.ResourceID, &key.Period)
	if err != nil {
		return Clarification{}, err
	}
	return s.resolveClarification(ctx, key, actorID, id, in)
}

func (s Service) ResolveClarificationByKey(ctx context.Context, branch, actorID string, in ResolveClarificationInput) (Clarification, error) {
	key := metering.Key{BranchID: branch, ResourceID: strings.TrimSpace(in.ResourceID), Period: strings.TrimSpace(in.Period)}
	if err := validateResolveInput(&in); err != nil {
		return Clarification{}, err
	}
	return s.resolveClarification(ctx, key, actorID, "", in)
}

func (s Service) resolveClarification(ctx context.Context, key metering.Key, actorID, id string, in ResolveClarificationInput) (Clarification, error) {
	tx, err := s.beginClarificationUpdate(ctx, key)
	if err != nil {
		return Clarification{}, err
	}
	defer tx.Rollback()

	stored, err := scanClarification(tx.QueryRowContext(ctx, clarificationByKey+" FOR UPDATE", key.BranchID, key.ResourceID, key.Period))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Clarification{}, err
	}
	if id != "" && stored.ID != id {
		return Clarification{}, sql.ErrNoRows
	}
	var existing *Clarification
	if err == nil {
		existing = &stored
	}
	alert, hasAlert, err := s.alertForClarification(ctx, key)
	if err != nil {
		return Clarification{}, err
	}
	calcID := ""
	unit := ""
	var qty *string
	if s.Usage != nil {
		calc, calcErr := s.Usage.Calculation(ctx, key)
		if calcErr == nil {
			calcID = calc.ID
			unit = calc.Unit
			qty = calc.Quantity
			if in.Action == "confirm_zero" {
				if calc.Coverage != "complete" || calc.Quantity == nil {
					return Clarification{}, metering.ErrInvalid
				}
				q, parseErr := decimal.NewFromString(*calc.Quantity)
				if parseErr != nil || !q.IsZero() {
					return Clarification{}, metering.ErrInvalid
				}
			}
		} else if !errors.Is(calcErr, sql.ErrNoRows) {
			return Clarification{}, calcErr
		} else if in.Action == "confirm_zero" {
			return Clarification{}, metering.ErrInvalid
		}
	} else if in.Action == "confirm_zero" {
		if !hasAlert || alert.Quantity == nil {
			return Clarification{}, metering.ErrInvalid
		}
		q, parseErr := decimal.NewFromString(*alert.Quantity)
		if parseErr != nil || !q.IsZero() {
			return Clarification{}, metering.ErrInvalid
		}
	}
	if calcID == "" && hasAlert {
		calcID = alert.CalculationID
		unit = alert.Unit
		qty = alert.Quantity
	}
	if calcID == "" && existing != nil {
		calcID = existing.CalculationID
	}

	sourceQueue := "clarify_data"
	reasonCode := ""
	prompt := ""
	alertID := analytics.AlertID(key)
	if existing != nil {
		sourceQueue = existing.SourceQueue
		reasonCode = existing.ReasonCode
		prompt = existing.Prompt
		if existing.AlertID != "" {
			alertID = existing.AlertID
		}
	}
	if hasAlert {
		sourceQueue = alert.Queue
		if alert.ReasonCode != "" {
			reasonCode = alert.ReasonCode
		} else if alert.Queue == "check_consumption" {
			reasonCode = "consumption_growth"
		}
		if prompt == "" {
			prompt = alert.Recommendation
		}
	} else if !hasAlert && existing == nil && in.Action == "confirm_zero" {
		reasonCode = "suspicious_zero"
		prompt = "Подтверждение нулевого расхода"
	} else if !hasAlert && existing == nil && in.Action != "confirm_zero" {
		return Clarification{}, metering.ErrInvalid
	}

	targetStatus := map[string]string{
		"confirm_zero":    "confirmed_zero",
		"confirm_context": "confirmed_context",
		"reading_updated": "reading_updated",
		"escalate":        "escalated",
	}[in.Action]

	var escalatedWorkID *string
	if in.Action == "escalate" {
		if existing != nil {
			escalatedWorkID = existing.EscalatedWorkID
			if existing.Status == "escalated" && existing.CalculationID == calcID && escalatedWorkID != nil {
				return *existing, nil
			}
		}
		workType := in.WorkType
		if workType != "" {
			var exists bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM work_types WHERE work_type=$1)`, workType).Scan(&exists); err != nil {
				return Clarification{}, err
			}
			if !exists {
				return Clarification{}, metering.ErrInvalid
			}
		} else {
			defaultType := "verification"
			if sourceQueue == "check_consumption" {
				defaultType = "inspection"
			}
			var foundType sql.NullString
			if err := tx.QueryRowContext(ctx, `SELECT work_type FROM work_types WHERE work_type IN ($1, 'inspection') ORDER BY (work_type=$1) DESC LIMIT 1`, defaultType).Scan(&foundType); err != nil && !errors.Is(err, sql.ErrNoRows) {
				return Clarification{}, err
			}
			if foundType.Valid {
				workType = foundType.String
			}
		}
		basisAlert := alert
		if !hasAlert {
			basisAlert = analytics.Alert{
				Key:            key,
				ID:             alertID,
				CalculationID:  calcID,
				Quantity:       qty,
				Unit:           unit,
				Signals:        []analytics.Signal{},
				Queue:          sourceQueue,
				ReasonCode:     reasonCode,
				MoneyStatus:    "no_comparable_rate",
				Recommendation: prompt,
			}
		}
		rawBasis, err := json.Marshal(basisAlert)
		if err != nil {
			return Clarification{}, err
		}
		noteText := in.Note
		if noteText == "" {
			noteText = "Передано сотрудником объекта в службу эксплуатации после сверки"
		}
		title := "Передано с объекта: " + noteText
		if utf8.RuneCountInString(title) > 500 {
			runes := []rune(title)
			title = string(runes[:500])
		}
		var existingWorkID string
		err = tx.QueryRowContext(ctx, `SELECT work_id::text FROM work_orders
 WHERE branch_id=$1 AND status <> 'cancelled'
   AND (work_id=$3::uuid OR alert_id=$2 OR (alert_id IS NULL AND original_basis->>'alert_id'=$2))
 ORDER BY (work_id IS NOT DISTINCT FROM $3::uuid) DESC, (alert_id IS NOT NULL) DESC, work_id LIMIT 1`, key.BranchID, alertID, escalatedWorkID).Scan(&existingWorkID)
		if err == nil {
			escalatedWorkID = &existingWorkID
		} else if errors.Is(err, sql.ErrNoRows) {
			var newWorkID string
			var workAlertID any = alertID
			var taken bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM work_orders WHERE alert_id=$1)`, alertID).Scan(&taken); err != nil {
				return Clarification{}, err
			}
			if taken || sourceQueue == "clarify_data" {
				workAlertID = nil
			}
			err = tx.QueryRowContext(ctx, `INSERT INTO work_orders(work_id, branch_id, alert_id, original_basis, title, work_type)
 VALUES (gen_random_uuid(), $1, $2, $3, $4, NULLIF($5, ''))
 ON CONFLICT (alert_id) DO UPDATE SET alert_id=excluded.alert_id RETURNING work_id::text`,
				key.BranchID, workAlertID, string(rawBasis), title, workType).Scan(&newWorkID)
			if err != nil {
				return Clarification{}, err
			}
			escalatedWorkID = &newWorkID
		} else {
			return Clarification{}, err
		}
		if in.Note == "" {
			in.Note = noteText
		}
	}

	c, err := scanClarification(tx.QueryRowContext(ctx, `INSERT INTO branch_clarifications(
	clarification_id, branch_id, resource_id, period, alert_id, source_queue, reason_code, calculation_id, prompt, status, resolution_note, requested_by, requested_at, resolved_by, resolved_at, escalated_work_id
) VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NULLIF($11,'')::uuid, now(), NULLIF($11,'')::uuid, now(), $12::uuid)
ON CONFLICT (branch_id, resource_id, period) DO UPDATE SET
	alert_id = excluded.alert_id,
	source_queue = excluded.source_queue,
	reason_code = excluded.reason_code,
	calculation_id = excluded.calculation_id,
	status = excluded.status,
	resolution_note = excluded.resolution_note,
	resolved_by = excluded.resolved_by,
	resolved_at = now(),
	escalated_work_id = COALESCE(excluded.escalated_work_id, branch_clarifications.escalated_work_id)
RETURNING `+clarificationColumns,
		key.BranchID, key.ResourceID, key.Period, alertID, sourceQueue, reasonCode, calcID, prompt, targetStatus, in.Note, actorID, escalatedWorkID))
	if err != nil {
		return Clarification{}, err
	}
	if err := tx.Commit(); err != nil {
		return Clarification{}, err
	}
	return c, nil
}

func (s Service) correctedCalculation(ctx context.Context, item Clarification) (string, error) {
	key := metering.Key{BranchID: item.BranchID, ResourceID: item.ResourceID, Period: item.Period}
	calc, err := s.Usage.Calculation(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if calc.ID == "" || calc.ID == item.CalculationID || calc.Coverage != "complete" || calc.Quantity == nil {
		return "", nil
	}
	// A reading author can have a narrower comparison scope than the requester.
	if item.requestedBy == "" {
		return "", nil
	}
	requester, err := s.ClarificationActor(ctx, item.requestedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !requester.Allows(registry.Clarify, key.BranchID) {
		return "", nil
	}
	alerts, err := s.Insights.Alerts(analytics.WithBranches(ctx, requester.BranchIDs), key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	for _, a := range alerts {
		if a.CalculationID != calc.ID || a.Queue == "clarify_data" || a.Queue == item.SourceQueue ||
			(item.SourceQueue == "check_consumption" && a.Queue == "insufficient_data") {
			return "", nil
		}
	}
	return calc.ID, nil
}

// SyncBranchClarifications closes open tasks after readings clear the original signal.
func (s Service) SyncBranchClarifications(ctx context.Context, branch, actorID string) error {
	if s.Usage == nil || s.ClarificationActor == nil {
		return nil
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT "+clarificationColumns+" FROM branch_clarifications WHERE branch_id=$1 AND status='open'", branch)
	if err != nil {
		return err
	}
	openItems, err := collectClarifications(rows)
	if err != nil {
		return err
	}
	for _, item := range openItems {
		calcID, err := s.correctedCalculation(ctx, item)
		if err != nil {
			return err
		}
		if calcID == "" {
			continue
		}
		if _, err := s.DB.ExecContext(ctx, `UPDATE branch_clarifications c
 SET status='reading_updated', resolution_note='Показания обновлены', resolved_by=NULLIF($2,'')::uuid, resolved_at=now(), calculation_id=$3
 WHERE c.clarification_id=$1::uuid AND c.status='open' AND c.calculation_id=$4 AND c.source_queue=$5 AND c.requested_by=$6::uuid
   AND EXISTS (SELECT 1 FROM monthly_usage m WHERE (m.branch_id,m.resource_id,m.period)=(c.branch_id,c.resource_id,c.period) AND m.calculation_id=$3)`,
			item.ID, actorID, calcID, item.CalculationID, item.SourceQueue, item.requestedBy); err != nil {
			return err
		}
	}
	return nil
}
