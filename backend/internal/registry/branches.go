package registry

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

type Branch struct {
	ID         string `json:"branch_id"`
	Name       string `json:"name"`
	Region     string `json:"region_id"`
	Area       string `json:"area_m2"`
	RegionName string `json:"region_name,omitempty"`
	TypeID     string `json:"type_id,omitempty"`
	TypeName   string `json:"type_name,omitempty"`
	Address    string `json:"address,omitempty"`
}

type BranchFilter struct {
	RegionID string
	TypeID   string
}

type BranchCard struct {
	Branch
	Address          string        `json:"address,omitempty"`
	Floors           *int          `json:"floors,omitempty"`
	EmployeeName     string        `json:"employee_name,omitempty"`
	ManagerName      string        `json:"manager_name,omitempty"`
	ConsumerCategory string        `json:"consumer_category"`
	IncludesVAT      bool          `json:"includes_vat"`
	OpeningHours     []OpeningHour `json:"opening_hours"`
	Equipment        []Equipment   `json:"equipment"`
}

type OpeningHour struct {
	Weekday  int     `json:"iso_weekday"`
	OpensAt  *string `json:"opens_at"`
	ClosesAt *string `json:"closes_at"`
}

type Equipment struct {
	ID       string `json:"equipment_id"`
	TypeID   string `json:"equipment_type"`
	TypeName string `json:"type_name"`
	Label    string `json:"label"`
	Active   bool   `json:"active"`
}

const branchSummaryColumns = `b.branch_id,b.name,b.region_id,b.area_m2::text,
 COALESCE(r.name,''),COALESCE(d.type_id,''),COALESCE(t.name,'')`

const branchJoins = ` FROM branches b
 LEFT JOIN regions r ON r.region_id=b.region_id
 LEFT JOIN branch_details d ON d.branch_id=b.branch_id
 LEFT JOIN branch_types t ON t.type_id=d.type_id`

type rowScanner interface{ Scan(...any) error }

type branchCardData struct {
	BranchCard
	employeeID, managerID *string
}

func (s Store) Branch(ctx context.Context, id string) (BranchCard, error) {
	card, err := s.readCard(ctx, id)
	return card.BranchCard, err
}

func (s Store) readCard(ctx context.Context, id string) (branchCardData, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return branchCardData{}, err
	}
	defer tx.Rollback()
	card, err := loadCard(ctx, tx, id)
	if err != nil {
		return branchCardData{}, err
	}
	return card, tx.Commit()
}

func loadCard(ctx context.Context, tx *sql.Tx, id string) (branchCardData, error) {
	b := branchCardData{BranchCard: BranchCard{OpeningHours: []OpeningHour{}, Equipment: []Equipment{}}}
	err := tx.QueryRowContext(ctx, `SELECT `+branchSummaryColumns+`,
 COALESCE(d.address,''),d.floors,COALESCE(e.display_name,ue.username,''),COALESCE(m.display_name,um.username,''),
 b.consumer_category,b.includes_vat,ue.id::text,um.id::text`+branchJoins+`
 LEFT JOIN archive_users old_e ON old_e.external_id=d.employee_id
 LEFT JOIN archive_users old_m ON old_m.external_id=d.manager_id
 LEFT JOIN public.users ue ON ue.id=COALESCE(d.employee_user_id,old_e.user_id)
 LEFT JOIN public.users um ON um.id=COALESCE(d.manager_user_id,old_m.user_id)
 LEFT JOIN archive_users e ON e.user_id=ue.id
 LEFT JOIN archive_users m ON m.user_id=um.id
 WHERE b.branch_id=$1`, id).Scan(&b.ID, &b.Name, &b.Region, &b.Area, &b.RegionName, &b.TypeID, &b.TypeName,
		&b.Address, &b.Floors, &b.EmployeeName, &b.ManagerName, &b.ConsumerCategory, &b.IncludesVAT, &b.employeeID, &b.managerID)
	if err != nil {
		return branchCardData{}, err
	}
	if err := loadOpeningHours(ctx, tx, &b.BranchCard); err != nil {
		return branchCardData{}, err
	}
	if err := loadEquipment(ctx, tx, &b.BranchCard); err != nil {
		return branchCardData{}, err
	}
	return b, nil
}

func loadOpeningHours(ctx context.Context, tx *sql.Tx, b *BranchCard) error {
	rows, err := tx.QueryContext(ctx, `SELECT iso_weekday,left(opens_at::text,5),left(closes_at::text,5)
 FROM opening_hours WHERE branch_id=$1 ORDER BY iso_weekday`, b.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var h OpeningHour
		if err := rows.Scan(&h.Weekday, &h.OpensAt, &h.ClosesAt); err != nil {
			return err
		}
		b.OpeningHours = append(b.OpeningHours, h)
	}
	return rows.Err()
}

func loadEquipment(ctx context.Context, tx *sql.Tx, b *BranchCard) error {
	rows, err := tx.QueryContext(ctx, `SELECT e.equipment_id,e.equipment_type,t.name,e.label,e.active
 FROM equipment e JOIN equipment_types t ON t.equipment_type=e.equipment_type
 WHERE e.branch_id=$1 ORDER BY e.equipment_id COLLATE "C"`, b.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var e Equipment
		if err := rows.Scan(&e.ID, &e.TypeID, &e.TypeName, &e.Label, &e.Active); err != nil {
			return err
		}
		b.Equipment = append(b.Equipment, e)
	}
	return rows.Err()
}

func (s Store) Branches(ctx context.Context, ids []string, filter BranchFilter) ([]Branch, error) {
	if len(ids) == 0 {
		return []Branch{}, nil
	}
	args := make([]any, 0, len(ids)+2)
	args = append(args, filter.RegionID, filter.TypeID)
	placeholders := make([]string, len(ids))
	for i, id := range ids {
		args = append(args, id)
		placeholders[i] = fmt.Sprintf("$%d", len(args))
	}
	query := `SELECT ` + branchSummaryColumns + `,COALESCE(d.address,'')` + branchJoins + `
 WHERE ($1='' OR b.region_id=$1) AND ($2='' OR d.type_id=$2)
 AND b.branch_id IN (` + strings.Join(placeholders, ",") + `) ORDER BY b.branch_id`
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]Branch, 0, len(ids))
	for rows.Next() {
		var b Branch
		if err := rows.Scan(&b.ID, &b.Name, &b.Region, &b.Area, &b.RegionName, &b.TypeID, &b.TypeName, &b.Address); err != nil {
			return nil, err
		}
		list = append(list, b)
	}
	return list, rows.Err()
}
