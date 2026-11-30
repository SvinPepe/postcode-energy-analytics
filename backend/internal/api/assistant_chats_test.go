package api

import (
	"encoding/json"
	"postcode.energy/backend/internal/assistant"
	"testing"
)

func TestNamedChatsPageAndSessionContinuity(t *testing.T) {
	h := newTestMux()
	first := doReq(h, "POST", "/api/v1/assistant/chats", "t-emp", nil, "")
	var chat assistant.Chat
	if first.Code != 200 || json.Unmarshal(first.Body.Bytes(), &chat) != nil || chat.ID == "" {
		t.Fatalf("create: %d %s", first.Code, first.Body)
	}
	path := "/api/v1/assistant/chats/" + chat.ID
	for _, body := range []string{
		`{"model":"local","question":"Расход воды?","context":{"section":"Учёт","branch_id":"branch-b","resource_id":"water","period":"2026-10"}}`,
		`{"model":"local","question":"А в сентябре?","context":{"section":"Реестр","period":"2026-09"}}`,
		`{"model":"local","question":"Обзор сети?","context":{"section":"Сеть","period":"2026-10"}}`,
	} {
		r := doReq(h, "POST", path+"/messages", "t-emp", []byte(body), "application/json")
		if r.Code != 200 {
			t.Fatalf("page change: %d %s", r.Code, r.Body)
		}
	}
	// Same account can reopen a named chat from a new login, while legacy
	// conversation IDs remain token-bound (covered by their existing test).
	doReq(h, "DELETE", "/api/v1/assistant/conversations", "t-emp", nil, "")
	r := doReq(h, "GET", path, "t-emp-other-session", nil, "")
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &chat) != nil || len(chat.Turns) != 3 {
		t.Fatalf("restore: %d %s", r.Code, r.Body)
	}
	for _, method := range []string{"GET", "DELETE", "PATCH"} {
		if r := doReq(h, method, path, "t-mgr", []byte(`{"title":"чужой"}`), "application/json"); r.Code != 404 {
			t.Fatalf("foreign %s: %d", method, r.Code)
		}
	}
	if r := doReq(h, "POST", path+"/messages", "t-emp", []byte(`{"question":"Чужое","model":"local","context":{"branch_id":"branch-a","resource_id":"water","period":"2026-10"}}`), "application/json"); r.Code != 403 {
		t.Fatalf("foreign page accepted: %d", r.Code)
	}
	if r := doReq(h, "PATCH", path, "t-emp", []byte(`{"title":"Вода и расходы"}`), "application/json"); r.Code != 200 {
		t.Fatalf("rename %d", r.Code)
	}
	if r := doReq(h, "DELETE", path, "t-emp", nil, ""); r.Code != 200 {
		t.Fatal(r.Code)
	}
	if r := doReq(h, "GET", path, "t-emp", nil, ""); r.Code != 404 {
		t.Fatal("deleted history visible")
	}
}
