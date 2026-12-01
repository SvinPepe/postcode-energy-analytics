package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"postcode.energy/backend/internal/registry"
)

type fieldStub struct{ writes int }

func (s *fieldStub) Fields(context.Context, string) ([]registry.CustomField, error) {
	return []registry.CustomField{{FieldDefinition: registry.FieldDefinition{ID: "note", Label: "Заметка", ValueType: "text"}, Value: json.RawMessage(`null`)}}, nil
}
func (s *fieldStub) SetField(_ context.Context, _ string, id string, value json.RawMessage) (registry.CustomField, error) {
	s.writes++
	return registry.CustomField{FieldDefinition: registry.FieldDefinition{ID: id, Label: "Заметка", ValueType: "text"}, Value: value}, nil
}
func (s *fieldStub) SaveFieldDefinition(_ context.Context, f registry.FieldDefinition, _ bool) (registry.FieldDefinition, error) {
	s.writes++
	return f, nil
}

func TestCustomFieldRouteRightsAndStrictInput(t *testing.T) {
	fields := &fieldStub{}
	auth := fakeAuth{}
	actors := map[string]registry.Actor{}
	for _, role := range []string{"employee", "branch_manager", "regional_manager", "city_manager", "federal_manager", "operations", "admin"} {
		auth[role] = role
		actors[role] = registry.Actor{UserID: role, Role: role, BranchIDs: []string{"branch-b"}}
	}
	s := Server{Auth: auth, Registry: &fakeRegistry{actors: actors, branches: map[string]registry.Branch{"branch-a": {ID: "branch-a"}, "branch-b": {ID: "branch-b"}}}, Fields: fields}
	mux := http.NewServeMux()
	s.Routes(mux)
	path := "/api/v1/branches/branch-b/custom-fields"
	for _, role := range []string{"employee", "branch_manager", "regional_manager", "city_manager", "federal_manager", "operations", "admin"} {
		if r := doReq(mux, "GET", path, role, nil, ""); r.Code != 200 {
			t.Fatalf("read %s: %d", role, r.Code)
		}
		want := 403
		if role == "employee" || role == "branch_manager" || role == "admin" {
			want = 200
		}
		if r := doReq(mux, "PUT", path+"/note", role, []byte(`{"value":"Сверено"}`), "application/json"); r.Code != want {
			t.Fatalf("write %s: %d", role, r.Code)
		}
		want = 403
		if role == "admin" {
			want = 404
		}
		if r := doReq(mux, "PUT", "/api/v1/branches/branch-a/custom-fields/note", role, []byte(`{"value":"чужое"}`), "application/json"); r.Code != want {
			t.Fatalf("foreign write %s: %d", role, r.Code)
		}
		if role != "admin" {
			if r := doReq(mux, "GET", "/api/v1/branches/branch-a/custom-fields", role, nil, ""); r.Code != 403 {
				t.Fatalf("foreign read %s: %d", role, r.Code)
			}
		}
	}
	writes := fields.writes
	if r := doReq(mux, "PUT", path+"/note", "employee", []byte(`{"value":"x","branch_id":"branch-a"}`), "application/json"); r.Code != 400 {
		t.Fatalf("scope injection: %d", r.Code)
	}
	if fields.writes != writes {
		t.Fatal("invalid body reached storage")
	}
	if r := doReq(mux, "GET", path, "", nil, ""); r.Code != 401 {
		t.Fatal("anonymous read allowed")
	}
	for _, role := range []string{"employee", "branch_manager", "admin"} {
		want := 403
		if role == "admin" {
			want = 201
		}
		if r := doReq(mux, "POST", "/api/v1/admin/custom-field-definitions", role, []byte(`{"field_id":"note","label":"Заметка","value_type":"text"}`), "application/json"); r.Code != want {
			t.Fatalf("definition %s: %d", role, r.Code)
		}
	}
}
