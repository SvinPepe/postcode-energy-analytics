package registry

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"

	"postcode.energy/backend/internal/migrate"
)

type EquipmentInput struct {
	ID     string `json:"equipment_id"`
	TypeID string `json:"equipment_type"`
	Label  string `json:"label"`
	Active *bool  `json:"active"`
}

type BranchInput struct {
	Name             string           `json:"name"`
	RegionID         string           `json:"region_id"`
	Area             string           `json:"area_m2"`
	TypeID           string           `json:"type_id,omitempty"`
	Address          string           `json:"address,omitempty"`
	Floors           *int             `json:"floors,omitempty"`
	EmployeeUserID   *string          `json:"employee_user_id,omitempty"`
	ManagerUserID    *string          `json:"manager_user_id,omitempty"`
	ConsumerCategory string           `json:"consumer_category"`
	IncludesVAT      *bool            `json:"includes_vat"`
	OpeningHours     []OpeningHour    `json:"opening_hours,omitempty"`
	Equipment        []EquipmentInput `json:"equipment,omitempty"`
}

type AdminBranch struct {
	ID string `json:"branch_id"`
	BranchInput
}

func editableCard(card branchCardData) AdminBranch {
	equipment := make([]EquipmentInput, 0, len(card.Equipment))
	for _, item := range card.Equipment {
		equipment = append(equipment, EquipmentInput{ID: item.ID, TypeID: item.TypeID, Label: item.Label, Active: &item.Active})
	}
	return AdminBranch{ID: card.ID, BranchInput: BranchInput{
		Name: card.Name, RegionID: card.Region, Area: card.Area, TypeID: card.TypeID,
		Address: card.Address, Floors: card.Floors, EmployeeUserID: card.employeeID, ManagerUserID: card.managerID,
		ConsumerCategory: card.ConsumerCategory, IncludesVAT: &card.IncludesVAT, OpeningHours: card.OpeningHours, Equipment: equipment,
	}}
}

func (s Store) AdminBranch(ctx context.Context, id string) (AdminBranch, error) {
	card, err := s.readCard(ctx, id)
	if err != nil {
		return AdminBranch{}, err
	}
	return editableCard(card), nil
}

func (input BranchInput) validate(id string) error {
	if !ValidCode(id) || input.Name == "" || input.ConsumerCategory == "" ||
		(input.TypeID != "" && !ValidCode(input.TypeID)) ||
		!positiveDecimal(input.Area) || input.IncludesVAT == nil ||
		(input.Floors != nil && (*input.Floors <= 0 || *input.Floors > math.MaxInt32)) {
		return ErrInvalid
	}
	var days [8]bool
	for _, day := range input.OpeningHours {
		if day.Weekday < 1 || day.Weekday > 7 || days[day.Weekday] {
			return ErrInvalid
		}
		days[day.Weekday] = true
		if day.OpensAt == nil && day.ClosesAt == nil {
			continue
		}
		if day.OpensAt == nil || day.ClosesAt == nil || !clockTime(*day.OpensAt) ||
			(*day.ClosesAt != "24:00" && !clockTime(*day.ClosesAt)) || *day.OpensAt >= *day.ClosesAt {
			return ErrInvalid
		}
	}
	seen := make(map[string]bool, len(input.Equipment))
	for _, item := range input.Equipment {
		if !ValidCode(item.ID) || !ValidCode(item.TypeID) || strings.TrimSpace(item.Label) == "" || item.Active == nil || seen[item.ID] {
			return ErrInvalid
		}
		seen[item.ID] = true
	}
	return nil
}

func clockTime(value string) bool {
	_, err := time.Parse("15:04", value)
	return len(value) == 5 && err == nil
}

func responsibleID(ctx context.Context, tx *sql.Tx, input *string, role string) (*uuid.UUID, error) {
	if input == nil {
		return nil, nil
	}
	id, err := uuid.Parse(*input)
	if err != nil {
		return nil, ErrInvalid
	}
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (
 SELECT FROM actors a JOIN public.users u ON u.id=a.user_id
 WHERE a.user_id=$1 AND a.role=$2 AND u.deleted_at IS NULL)`, id, role).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrInvalid
	}
	return &id, nil
}

func (s Store) SaveBranch(ctx context.Context, id string, input BranchInput, create bool) (AdminBranch, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.TypeID = strings.TrimSpace(input.TypeID)
	input.Address = strings.TrimSpace(input.Address)
	input.ConsumerCategory = strings.TrimSpace(input.ConsumerCategory)
	if err := input.validate(id); err != nil {
		return AdminBranch{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return AdminBranch{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, migrate.WriteLock); err != nil {
		return AdminBranch{}, err
	}
	reprice, err := saveBranchBase(ctx, tx, id, input, create)
	if err != nil {
		return AdminBranch{}, err
	}
	if err := saveBranchDetails(ctx, tx, id, input); err != nil {
		return AdminBranch{}, err
	}
	if reprice {
		if s.RefreshBranch == nil {
			return AdminBranch{}, errors.New("monthly refresh is required for branch tariff changes")
		}
		if err := s.RefreshBranch(ctx, tx, id); err != nil {
			return AdminBranch{}, err
		}
	}
	card, err := loadCard(ctx, tx, id)
	if err != nil {
		return AdminBranch{}, err
	}
	return editableCard(card), tx.Commit()
}

func saveBranchBase(ctx context.Context, tx *sql.Tx, id string, input BranchInput, create bool) (bool, error) {
	reprice := false
	if !create {
		var region, category string
		var vat bool
		if err := tx.QueryRowContext(ctx, `SELECT region_id,consumer_category,includes_vat
 FROM branches WHERE branch_id=$1 FOR UPDATE`, id).Scan(&region, &category, &vat); err != nil {
			return false, err
		}
		reprice = region != input.RegionID || category != input.ConsumerCategory || vat != *input.IncludesVAT
	}
	if err := ValidateRegion(ctx, tx, input.RegionID); err != nil {
		return false, err
	}
	query := `UPDATE branches SET name=$2,region_id=$3,area_m2=$4,consumer_category=$5,includes_vat=$6,
 city_id=CASE WHEN region_id=$3 THEN city_id END,
 latitude=CASE WHEN region_id=$3 THEN latitude END,
 longitude=CASE WHEN region_id=$3 THEN longitude END WHERE branch_id=$1`
	if create {
		query = `INSERT INTO branches (branch_id,name,region_id,area_m2,consumer_category,includes_vat) VALUES ($1,$2,$3,$4,$5,$6)`
	}
	_, err := tx.ExecContext(ctx, query, id, input.Name, input.RegionID, input.Area, input.ConsumerCategory, *input.IncludesVAT)
	return reprice, adminWriteError(err)
}

func saveBranchDetails(ctx context.Context, tx *sql.Tx, id string, input BranchInput) error {
	employee, err := responsibleID(ctx, tx, input.EmployeeUserID, "employee")
	if err != nil {
		return err
	}
	manager, err := responsibleID(ctx, tx, input.ManagerUserID, "branch_manager")
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO branch_details (branch_id,type_id,address,floors,employee_user_id,manager_user_id)
 VALUES ($1,NULLIF($2,''),NULLIF($3,''),$4,$5,$6)
 ON CONFLICT (branch_id) DO UPDATE SET type_id=excluded.type_id,address=excluded.address,floors=excluded.floors,
 employee_id=NULL,manager_id=NULL,employee_user_id=excluded.employee_user_id,manager_user_id=excluded.manager_user_id`,
		id, input.TypeID, input.Address, input.Floors, employee, manager); err != nil {
		return adminWriteError(err)
	}
	for _, day := range input.OpeningHours {
		if _, err := tx.ExecContext(ctx, `INSERT INTO opening_hours (branch_id,iso_weekday,opens_at,closes_at)
 VALUES ($1,$2,$3::text::time,$4::text::time) ON CONFLICT (branch_id,iso_weekday)
 DO UPDATE SET opens_at=excluded.opens_at,closes_at=excluded.closes_at`, id, day.Weekday, day.OpensAt, day.ClosesAt); err != nil {
			return adminWriteError(err)
		}
	}
	for _, item := range input.Equipment {
		var saved string
		err := tx.QueryRowContext(ctx, `INSERT INTO equipment (equipment_id,branch_id,equipment_type,label,active)
 VALUES ($1,$2,$3,$4,$5) ON CONFLICT (equipment_id) DO UPDATE SET
 equipment_type=excluded.equipment_type,label=excluded.label,active=excluded.active
 WHERE equipment.branch_id=excluded.branch_id RETURNING equipment_id`, item.ID, id, item.TypeID, strings.TrimSpace(item.Label), *item.Active).Scan(&saved)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: код оборудования уже используется на другом объекте", ErrConflict)
		}
		if err != nil {
			return adminWriteError(err)
		}
	}
	return nil
}
