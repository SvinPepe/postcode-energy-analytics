package api

import (
	"context"
	"reflect"
	"testing"

	"postcode.energy/backend/internal/analytics"
	"postcode.energy/backend/internal/registry"
)

type assistantNetworkStub struct {
	scope []string
	query analytics.NetworkQuery
	rows  []analytics.NetworkRow
}

func (n *assistantNetworkStub) Network(_ context.Context, ids []string, q analytics.NetworkQuery) (analytics.NetworkReport, error) {
	n.scope = append([]string(nil), ids...)
	n.query = q
	return analytics.NetworkReport{Rows: n.rows}, nil
}
func TestAssistantPageTerritoryNarrowsServerScope(t *testing.T) {
	n := &assistantNetworkStub{rows: []analytics.NetworkRow{{NetworkArea: analytics.NetworkArea{ID: "branch-b"}, BranchID: "branch-b"}}}
	s := Server{Network: n}
	a := registry.Actor{BranchIDs: []string{"branch-a", "branch-b"}}
	p := assistantPageContext{RegionID: "66", CityID: "EKB", Kind: "sorting_center"}
	ids, err := s.assistantPageBranches(context.Background(), a, p, "2026-10", "EL")
	if err != nil || !reflect.DeepEqual(ids, []string{"branch-b"}) {
		t.Fatalf("scope %v %v", ids, err)
	}
	if !reflect.DeepEqual(n.scope, a.BranchIDs) || n.query.RegionID != "66" || n.query.CityID != "EKB" || n.query.Kind != "sorting_center" || n.query.Level != "object" {
		t.Fatalf("query %+v, scope %v", n.query, n.scope)
	}
	n.rows = nil
	ids, err = s.assistantPageBranches(context.Background(), a, p, "2026-10", "EL")
	if err != nil || len(ids) != 0 {
		t.Fatal("empty selection broadened", ids, err)
	}
	n.rows = []analytics.NetworkRow{{BranchID: "foreign"}}
	if _, err = s.assistantPageBranches(context.Background(), a, p, "2026-10", "EL"); err == nil {
		t.Fatal("foreign reader result accepted")
	}
	if _, err = (Server{}).assistantPageBranches(context.Background(), a, p, "2026-10", "EL"); err == nil {
		t.Fatal("unavailable filter silently ignored")
	}
	p.BranchID = "branch-a"
	ids, err = s.assistantPageBranches(context.Background(), a, p, "2026-10", "EL")
	if err != nil || !reflect.DeepEqual(ids, []string{"branch-a"}) {
		t.Fatal("explicit open object lost", ids, err)
	}
	p.BranchID = "foreign"
	if _, err = s.assistantPageBranches(context.Background(), a, p, "2026-10", "EL"); err == nil {
		t.Fatal("foreign object accepted")
	}
}

func TestAssistantBranchSearchUsesNameAndCode(t *testing.T) {
	rows := []registry.Branch{
		{ID: "NET-66-EKB-SORT-01", Name: "Сортировочный центр Екатеринбург №01", Address: "Екатеринбург, демонстрационный адрес 19"},
		{ID: "NET-66-EKB-SORT-02", Name: "Сортировочный центр Екатеринбург №02", Address: "Екатеринбург, демонстрационный адрес 20"},
		{ID: "NET-66-NTG-SORT-01", Name: "Сортировочный центр Нижний Тагил №01", Address: "Нижний Тагил, демонстрационный адрес 19"},
	}
	for _, q := range []string{"Екатеринбург №01", "NET-66-EKB-SORT-01", "центр екатеринбург 01", "екатеринбург адрес 19"} {
		found := searchAssistantBranches(rows, q)
		if len(found) != 1 || found[0].ID != rows[0].ID {
			t.Fatalf("%q: %+v", q, found)
		}
	}
	if len(searchAssistantBranches(rows, "несуществующий")) != 0 {
		t.Fatal("unknown object was substituted")
	}
}
