package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestAssistantScopeAndStrictInput(t *testing.T) {
	h := newTestMux()
	for _, tc := range []struct {
		path, token, body string
		status            int
	}{
		{"branch-b", "t-emp", `{"model":"local","question":"Расход?"}`, 200},
		{"branch-a", "t-emp", `{"model":"local","question":"Расход?"}`, 403},
		{"branch-b", "", `{"model":"local","question":"Расход?"}`, 401},
		{"branch-b", "t-emp", `{"model":"local","question":"Расход?","branch_id":"branch-a"}`, 400},
		{"branch-b", "t-emp", `{"model":"https://evil.example","question":"Расход?"}`, 400},
	} {
		r := doReq(h, "POST", "/api/v1/branches/"+tc.path+"/assistant?resource_id=water&period=2026-10", tc.token, []byte(tc.body), "application/json")
		if r.Code != tc.status {
			t.Fatalf("%s %s: %d %s", tc.path, tc.token, r.Code, r.Body.String())
		}
		if r.Code == http.StatusOK && (!strings.Contains(r.Body.String(), `"mode":"local"`) || strings.Contains(r.Body.String(), `"assignee"`)) {
			t.Fatal("unexpected source or personal data")
		}
	}
}
