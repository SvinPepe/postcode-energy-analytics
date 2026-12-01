package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"postcode.energy/backend/internal/assistant"
	"postcode.energy/backend/internal/operations"
	"postcode.energy/backend/internal/registry"
	"strings"
	"testing"
)

type actionWorks struct {
	fakeWorks
	calls int
}

func (w *actionWorks) PlanOnce(_ context.Context, branch, id string, p operations.PlanInput) (operations.Work, error) {
	w.calls++
	return operations.Work{ID: id, BranchID: branch, Title: p.Title, Status: "requested"}, nil
}
func TestAssistantConfirmChecksCurrentAuthorityAndDoesNotRepeat(t *testing.T) {
	for _, role := range []string{"operations", "branch_manager"} {
		t.Run(role, func(t *testing.T) { checkAssistantConfirm(t, role) })
	}
}

func checkAssistantConfirm(t *testing.T, role string) {
	t.Helper()
	actor := registry.Actor{UserID: "owner", Role: role, BranchIDs: []string{"branch-b"}}
	reg := &fakeRegistry{actors: map[string]registry.Actor{"owner": actor, "other": {UserID: "other", Role: "operations", BranchIDs: actor.BranchIDs}, "employee": {UserID: "employee", Role: "employee", BranchIDs: actor.BranchIDs}}}
	runtime, _ := assistant.NewRuntime("", "secret", assistant.Service{}, nil)
	actions, _ := assistant.NewActions("", "secret")
	works := &actionWorks{}
	server := Server{Auth: fakeAuth{"token": "owner", "other-token": "other", "employee-token": "employee"}, Registry: reg, AIRuntime: runtime, AIActions: actions, Works: works}
	mux := http.NewServeMux()
	server.Routes(mux)
	req := httptest.NewRequest("POST", "/", nil)
	req.Header.Set("Authorization", "Bearer token")
	draft, err := actions.Propose(assistant.Action{Owner: actor.UserID, Authority: assistantAuthority(actor, req), Kind: "prepare_work", BranchID: "branch-b", Input: json.RawMessage(`{"title":"Проверка","work_type":"inspection","due_date":"2026-12-01","assignee":"Иванов"}`)})
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/assistant/actions/" + draft.ID + "/confirm"
	for _, token := range []string{"other-token", "employee-token"} {
		if res := doReq(mux, "POST", path, token, nil, ""); res.Code != 403 {
			t.Fatalf("foreign confirm %d %s", res.Code, res.Body.String())
		}
	}
	reg.actors["owner"] = registry.Actor{UserID: "owner", Role: role, BranchIDs: []string{"branch-a"}}
	if res := doReq(mux, "POST", path, "token", nil, ""); res.Code != 403 {
		t.Fatal("revoked authority accepted")
	}
	reg.actors["owner"] = actor
	for i := 0; i < 2; i++ {
		res := doReq(mux, "POST", path, "token", nil, "")
		if res.Code != 200 || !strings.Contains(res.Body.String(), `"status":"applied"`) {
			t.Fatalf("confirm %d %s", res.Code, res.Body.String())
		}
	}
	if works.calls != 1 {
		t.Fatalf("repeated mutation: %d", works.calls)
	}
	if res := doReq(mux, "GET", "/assistant/actions", "other-token", nil, ""); res.Code != 404 {
		t.Fatal("unversioned route")
	}
}
func TestAssistantStreamingLocalAndLogout(t *testing.T) {
	mux := newTestMux()
	path := "/api/v1/branches/branch-b/assistant?resource_id=water&period=2026-10&stream=1"
	res := doReq(mux, "POST", path, "t-emp", []byte(`{"model":"local","question":"Расход?"}`), "application/json")
	if res.Code != 200 || !strings.HasPrefix(res.Header().Get("Content-Type"), "text/event-stream") || !strings.Contains(res.Body.String(), `"type":"done"`) {
		t.Fatalf("SSE failed: %d %s", res.Code, res.Body.String())
	}
	var reply assistant.Reply
	for _, line := range strings.Split(res.Body.String(), "\n") {
		if strings.HasPrefix(line, "data: ") {
			var event struct {
				Type string          `json:"type"`
				Data json.RawMessage `json:"data"`
			}
			json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &event)
			if event.Type == "done" {
				json.Unmarshal(event.Data, &reply)
			}
		}
	}
	if reply.ConversationID == "" {
		t.Fatal("missing conversation")
	}
	if cleared := doReq(mux, "DELETE", "/api/v1/assistant/conversations", "t-emp", nil, ""); cleared.Code != 200 {
		t.Fatal("logout cleanup failed")
	}
	body, _ := json.Marshal(map[string]string{"model": "local", "question": "Продолжи", "conversation_id": reply.ConversationID})
	if res = doReq(mux, "POST", strings.TrimSuffix(path, "&stream=1"), "t-emp", body, "application/json"); res.Code != 409 {
		t.Fatal("logout history survived")
	}
}
func TestAssistantSSEOverRealHTTP(t *testing.T) {
	server := httptest.NewServer(newTestMux())
	defer server.Close()
	req, _ := http.NewRequest("POST", server.URL+"/api/v1/branches/branch-b/assistant?resource_id=water&period=2026-10&stream=1", strings.NewReader(`{"model":"local","question":"Расход?"}`))
	req.Header.Set("Authorization", "Bearer t-emp")
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(raw), `"type":"done"`) {
		t.Fatalf("HTTP streaming failed: %s", raw)
	}
}
