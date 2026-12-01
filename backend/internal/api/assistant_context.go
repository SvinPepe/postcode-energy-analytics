package api

import (
	"context"
	"slices"
	"strings"
	"unicode"

	"postcode.energy/backend/internal/analytics"
	"postcode.energy/backend/internal/metering"
	"postcode.energy/backend/internal/registry"
)

func searchAssistantBranches(rows []registry.Branch, query string) []registry.Branch {
	words := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	result := []registry.Branch{}
	if len(words) == 0 {
		return result
	}
	for _, row := range rows {
		text := strings.ToLower(row.Name + " " + row.ID + " " + row.Address)
		matches := true
		for _, word := range words {
			if !strings.Contains(text, word) {
				matches = false
				break
			}
		}
		if matches {
			result = append(result, row)
		}
	}
	return result
}

type assistantPageContext struct {
	Section    string `json:"section"`
	BranchID   string `json:"branch_id"`
	ResourceID string `json:"resource_id"`
	Period     string `json:"period"`
	RegionID   string `json:"region_id"`
	CityID     string `json:"city_id"`
	Kind       string `json:"kind"`
}

func (p assistantPageContext) filtered() bool {
	return p.RegionID != "" || p.CityID != "" || p.Kind != ""
}

// Resolve the page selection through the same server reader as the map. Client
// filters narrow the current actor's access; no client-supplied ID list is trusted.
func (s Server) assistantPageBranches(ctx context.Context, a registry.Actor, p assistantPageContext, period, resource string) ([]string, error) {
	if len(p.RegionID) > 80 || len(p.CityID) > 80 || len(p.Kind) > 80 {
		return nil, metering.ErrInvalid
	}
	if p.BranchID != "" {
		if !slices.Contains(a.BranchIDs, p.BranchID) {
			return nil, HTTPError{403, "Объект недоступен"}
		}
		return []string{p.BranchID}, nil
	}
	if !p.filtered() {
		return append([]string(nil), a.BranchIDs...), nil
	}
	if s.Network == nil {
		return nil, HTTPError{503, "Проверка выбранной территории недоступна"}
	}
	report, err := s.Network.Network(ctx, a.BranchIDs, analytics.NetworkQuery{Period: period, ResourceID: resource, RegionID: p.RegionID, CityID: p.CityID, Kind: p.Kind, Level: "object"})
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, row := range report.Rows {
		id := row.BranchID
		if id == "" {
			id = row.ID
		}
		if !slices.Contains(a.BranchIDs, id) {
			return nil, HTTPError{403, "Область доступа изменилась"}
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}
