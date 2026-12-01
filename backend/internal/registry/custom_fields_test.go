package registry

import (
	"encoding/json"
	"testing"
)

func TestCustomFieldJSONPreservesTypesAndDecimalPrecision(t *testing.T) {
	for _, tc := range []struct{ kind, raw, want string }{
		{"text", `"  текст  "`, `"  текст  "`},
		{"text", `""`, `""`},
		{"number", `"9007199254740993.01"`, `9007199254740993.01`},
		{"number", `0`, `0`},
		{"number", `"-2.50"`, `-2.50`},
		{"boolean", `false`, `false`},
		{"date", `"2028-02-29"`, `"2028-02-29"`},
		{"number", `null`, `null`},
	} {
		raw, err := fieldJSON(tc.kind, json.RawMessage(tc.raw))
		if err != nil || string(raw) != tc.want {
			t.Fatalf("%s %s: %s %v", tc.kind, tc.raw, raw, err)
		}
	}
	if got := string(fieldAPIJSON("number", []byte("9007199254740993.01"))); got != `"9007199254740993.01"` {
		t.Fatal("numeric response lost digits", got)
	}
	for _, tc := range []struct{ kind, raw string }{
		{"number", `""`}, {"number", `"NaN"`}, {"number", `1e99999999`}, {"number", `true`},
		{"boolean", `"false"`}, {"text", `12`}, {"text", `"\u0000"`}, {"date", `"2026-02-29"`},
		{"date", `"2026-12-01T00:00:00Z"`}, {"number", `1 2`}, {"text", ``},
	} {
		if _, err := fieldJSON(tc.kind, json.RawMessage(tc.raw)); err == nil {
			t.Fatalf("accepted %s %s", tc.kind, tc.raw)
		}
	}
}
