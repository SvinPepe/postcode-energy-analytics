package api

import (
	"encoding/json"
	"net/http"
	"postcode.energy/backend/internal/assistant"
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

func TestAssistantConversationOwnershipAndScope(t *testing.T) {
	h := newTestMux()
	path := "/api/v1/branches/branch-b/assistant?resource_id=water&period=2026-10"
	first := doReq(h, "POST", path, "t-emp", []byte(`{"model":"local","question":"Расход?"}`), "application/json")
	var reply assistant.Reply
	if err := json.Unmarshal(first.Body.Bytes(), &reply); err != nil || reply.ConversationID == "" {
		t.Fatal("missing conversation")
	}
	body, _ := json.Marshal(map[string]string{"model": "local", "question": "А какие работы?", "conversation_id": reply.ConversationID})
	for _, tc := range []struct {
		token, path string
		status      int
	}{{"t-emp", path, 200}, {"t-mgr", path, 409}, {"t-emp-other-session", path, 409}, {"t-emp", strings.Replace(path, "2026-10", "2026-09", 1), 409}} {
		r := doReq(h, "POST", tc.path, tc.token, body, "application/json")
		if r.Code != tc.status {
			t.Fatalf("%s: %d %s", tc.token, r.Code, r.Body.String())
		}
	}
	// Another user cannot erase the owner's context.
	doReq(h, "DELETE", "/api/v1/assistant/conversations/"+reply.ConversationID, "t-mgr", nil, "")
	if r := doReq(h, "POST", path, "t-emp", body, "application/json"); r.Code != 200 {
		t.Fatal("foreign delete erased history")
	}
	doReq(h, "DELETE", "/api/v1/assistant/conversations/"+reply.ConversationID, "t-emp", nil, "")
	if r := doReq(h, "POST", path, "t-emp", body, "application/json"); r.Code != 409 {
		t.Fatal("deleted history accepted")
	}
}
