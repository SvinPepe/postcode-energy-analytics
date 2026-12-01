package registry

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type CustomField struct {
	FieldDefinition
	Value json.RawMessage `json:"value"`
}
type FieldRepository interface {
	Fields(context.Context, string) ([]CustomField, error)
	SaveFieldDefinition(context.Context, FieldDefinition, bool) (FieldDefinition, error)
	SetField(context.Context, string, string, json.RawMessage) (CustomField, error)
}

func (s Store) Fields(ctx context.Context, branch string) ([]CustomField, error) {
	var exists bool
	if err := s.DB.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM branches WHERE branch_id=$1)", branch).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, sql.ErrNoRows
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT d.field_id,d.label,d.value_type,v.value FROM custom_field_definitions d LEFT JOIN custom_field_values v ON v.field_id=d.field_id AND v.branch_id=$1 ORDER BY d.label,d.field_id`, branch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []CustomField{}
	for rows.Next() {
		var f CustomField
		var raw []byte
		if err = rows.Scan(&f.ID, &f.Label, &f.ValueType, &raw); err != nil {
			return nil, err
		}
		f.Value = fieldAPIJSON(f.ValueType, raw)
		result = append(result, f)
	}
	return result, rows.Err()
}
func (s Store) SaveFieldDefinition(ctx context.Context, input FieldDefinition, create bool) (FieldDefinition, error) {
	input.Label = strings.TrimSpace(input.Label)
	if !ValidCode(input.ID) || input.Label == "" || strings.ContainsRune(input.Label, 0) || utf8.RuneCountInString(input.Label) > 160 || !slices.Contains([]string{"text", "number", "date", "boolean"}, input.ValueType) {
		return FieldDefinition{}, ErrInvalid
	}
	if create {
		_, err := s.DB.ExecContext(ctx, `INSERT INTO custom_field_definitions(field_id,label,value_type) VALUES($1,$2,$3)`, input.ID, input.Label, input.ValueType)
		return input, adminWriteError(err)
	}
	// Existing types remain immutable so imported and manually entered values
	// cannot be reinterpreted or erased by a definition edit.
	var kind string
	err := s.DB.QueryRowContext(ctx, `UPDATE custom_field_definitions SET label=$2 WHERE field_id=$1 AND value_type=$3 RETURNING value_type`, input.ID, input.Label, input.ValueType).Scan(&kind)
	if err == sql.ErrNoRows {
		if check := s.DB.QueryRowContext(ctx, `SELECT value_type FROM custom_field_definitions WHERE field_id=$1`, input.ID).Scan(&kind); check != nil {
			return FieldDefinition{}, check
		}
		return FieldDefinition{}, ErrInvalid
	}
	return input, adminWriteError(err)
}

var customNumber = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)

func fieldJSON(kind string, raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 || len(raw) > 65536 {
		return nil, ErrInvalid
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if decoder.Decode(&value) != nil {
		return nil, ErrInvalid
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return nil, ErrInvalid
	}
	if value == nil {
		return json.RawMessage("null"), nil
	}
	valid := false
	switch kind {
	case "text":
		text, ok := value.(string)
		valid = ok && !strings.ContainsRune(text, 0) && utf8.RuneCountInString(text) <= 4000
	case "number":
		var number string
		switch n := value.(type) {
		case json.Number:
			number = string(n)
		case string:
			number = n
		}
		valid = number != "" && len(number) <= 64 && customNumber.MatchString(number)
		if valid {
			value = json.Number(number)
		}
	case "date":
		text, ok := value.(string)
		if ok {
			_, err := time.Parse(time.DateOnly, text)
			valid = err == nil && len(text) == 10
		}
	case "boolean":
		_, valid = value.(bool)
	}
	if !valid {
		return nil, ErrInvalid
	}
	encoded, err := json.Marshal(value)
	return encoded, err
}

// Decimal text in the HTTP API preserves digits beyond JavaScript's Number.
// Storage remains a JSON number, compatible with imported field values.
func fieldAPIJSON(kind string, raw []byte) json.RawMessage {
	if raw == nil || string(raw) == "null" {
		return json.RawMessage("null")
	}
	if kind == "number" {
		encoded, _ := json.Marshal(string(raw))
		return encoded
	}
	return raw
}

func (s Store) SetField(ctx context.Context, branch, id string, raw json.RawMessage) (CustomField, error) {
	if !ValidCode(id) {
		return CustomField{}, ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return CustomField{}, err
	}
	defer tx.Rollback()
	var result CustomField
	if err = tx.QueryRowContext(ctx, `SELECT field_id,label,value_type FROM custom_field_definitions WHERE field_id=$1 FOR SHARE`, id).Scan(&result.ID, &result.Label, &result.ValueType); err != nil {
		return CustomField{}, err
	}
	var exists bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM branches WHERE branch_id=$1)`, branch).Scan(&exists); err != nil {
		return CustomField{}, err
	}
	if !exists {
		return CustomField{}, sql.ErrNoRows
	}
	value, err := fieldJSON(result.ValueType, raw)
	if err != nil {
		return CustomField{}, err
	}
	if string(value) == "null" {
		_, err = tx.ExecContext(ctx, `DELETE FROM custom_field_values WHERE branch_id=$1 AND field_id=$2`, branch, id)
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO custom_field_values(branch_id,field_id,value_type,value) VALUES($1,$2,$3,$4::jsonb) ON CONFLICT(branch_id,field_id) DO UPDATE SET value=EXCLUDED.value`, branch, id, result.ValueType, string(value))
	}
	if err != nil {
		return CustomField{}, adminWriteError(err)
	}
	if err = tx.Commit(); err != nil {
		return CustomField{}, err
	}
	result.Value = fieldAPIJSON(result.ValueType, value)
	return result, nil
}
