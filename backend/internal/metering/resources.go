package metering

import (
	"context"
)

type BranchResource struct {
	ID    string `json:"resource_id"`
	Name  string `json:"name"`
	Unit  string `json:"unit"`
	Label string `json:"unit_label"`
}

func (s Store) Resources(ctx context.Context, branch string) ([]BranchResource, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT r.resource_id,r.name,r.unit,r.unit_label
 FROM resources r
 WHERE EXISTS (SELECT 1 FROM meters m WHERE m.branch_id=$1 AND m.resource_id=r.resource_id)
 ORDER BY (r.resource_id='water') DESC,r.name,r.resource_id`, branch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []BranchResource{}
	for rows.Next() {
		var resource BranchResource
		if err := rows.Scan(&resource.ID, &resource.Name, &resource.Unit, &resource.Label); err != nil {
			return nil, err
		}
		result = append(result, resource)
	}
	return result, rows.Err()
}
