package metering

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type CounterEvent struct {
	MeterID       string `json:"meter_id"`
	Date          string `json:"event_date"`
	Kind          string `json:"kind"`
	PreviousFinal string `json:"previous_final"`
	NewInitial    string `json:"new_initial"`
}

// RecordEvent records a change of register at the end of the event day. The
// closing value belongs to the old register; the ordinary reading for that
// date becomes the starting value of the new register.
func (s Store) RecordEvent(ctx context.Context, author, branch string, e CounterEvent) (ImportResult, error) {
	if _, err := time.Parse(time.DateOnly, e.Date); err != nil ||
		(e.Kind != "replacement" && e.Kind != "reset") ||
		!number.MatchString(e.PreviousFinal) || !number.MatchString(e.NewInitial) {
		return ImportResult{}, ErrInvalid
	}
	var result ImportResult
	err := s.writeTransaction(ctx, func(tx *sql.Tx) error {
		meter, _, resource, err := lockMeter(ctx, tx, branch, e.MeterID)
		if err != nil {
			return err
		}
		r := Reading{MeterID: meter, Date: e.Date, Value: e.NewInitial}
		old, same, err := existingReading(ctx, tx, r)
		if err != nil {
			return err
		}
		var sameEvent bool
		err = tx.QueryRowContext(ctx, `SELECT kind=$3 AND previous_final=$4::numeric FROM meter_events
		   WHERE meter_id=$1 AND event_date=$2`, meter, e.Date, e.Kind, e.PreviousFinal).Scan(&sameEvent)
		switch {
		case err == nil && same && sameEvent:
			result.Unchanged++
			return nil
		case err == nil:
			return ErrConflict
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		if err := checkNeighbor(ctx, tx, previousReading, meter, e.Date, e.PreviousFinal); err != nil {
			return err
		}
		if err := checkNeighbor(ctx, tx, nextReading, meter, e.Date, e.NewInitial); err != nil {
			return err
		}
		if old.Valid && !same {
			// A reading already entered on that day may be the closing
			// reading. Only replace it when the operator confirms its value.
			_, closing, err := existingReading(ctx, tx, Reading{MeterID: meter, Date: e.Date, Value: e.PreviousFinal})
			if err != nil {
				return err
			}
			if !closing {
				return ErrConflict
			}
		}
		if !same {
			if err := persistReading(ctx, tx, r, old, author); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO meter_events(meter_id,event_date,kind,previous_final,recorded_by)
		 VALUES ($1,$2,$3,$4,NULLIF($5,'')::uuid)`, meter, e.Date, e.Kind, e.PreviousFinal, author); err != nil {
			return err
		}
		if old.Valid {
			result.Updated++
		} else {
			result.Inserted++
		}
		keys, err := readingKeys(branch, resource, e.Date)
		if err != nil {
			return err
		}
		return refresh(ctx, tx, keys)
	})
	if err != nil {
		return ImportResult{}, err
	}
	return result, nil
}
