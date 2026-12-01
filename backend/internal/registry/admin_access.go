package registry

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"postcode.energy/backend/internal/migrate"
)

type AdminUser struct {
	Actor
	DisplayName    string `json:"display_name"`
	Active         bool   `json:"active"`
	AccessEditable bool   `json:"access_editable"`
}

const actorTerritory = `CASE a.role
 WHEN 'regional_manager' THEN b.region_id=a.region_id
 WHEN 'operations' THEN b.region_id=a.region_id
 WHEN 'city_manager' THEN b.region_id=a.region_id AND b.city_id=a.city_id
 WHEN 'branch_manager' THEN b.branch_id=a.branch_id
 ELSE true END`

// Resolve default and explicit access in one snapshot. An empty explicit list
// denies all branches, including when the account has a default branch.
const accountQuery = `SELECT a.user_id::text, u.username, a.role, coalesce(x.display_name,u.username),
 u.active, coalesce(a.region_id,''), coalesce(a.city_id,''), coalesce(a.branch_id,''), x.user_id IS NOT NULL,
 to_json(ARRAY(
   SELECT b.branch_id FROM branches b
   WHERE ` + actorTerritory + ` AND CASE WHEN x.user_id IS NOT NULL OR a.branch_access_overridden THEN
     EXISTS (SELECT FROM actor_branch_access access WHERE access.user_id=a.user_id AND access.branch_id=b.branch_id)
   ELSE a.role IN ('admin','federal_manager','regional_manager','city_manager','operations','branch_manager')
     OR b.branch_id=a.branch_id OR b.region_id=a.region_id END
   ORDER BY b.branch_id
 ))
 FROM actors a JOIN public.users u ON u.id=a.user_id
 LEFT JOIN archive_users x ON x.user_id=a.user_id`

func scanAccount(row rowScanner) (AdminUser, error) {
	var account AdminUser
	var raw []byte
	err := row.Scan(&account.UserID, &account.Login, &account.Role, &account.DisplayName, &account.Active,
		&account.RegionID, &account.CityID, &account.BranchID, &account.archiveScope, &raw)
	if err != nil {
		return AdminUser{}, err
	}
	if err := json.Unmarshal(raw, &account.BranchIDs); err != nil {
		return AdminUser{}, err
	}
	account.AccessEditable = !account.Allows(Administer, "")
	return account, nil
}

func (s Store) AdminUsers(ctx context.Context) ([]AdminUser, error) {
	rows, err := s.DB.QueryContext(ctx, accountQuery+` WHERE u.deleted_at IS NULL ORDER BY u.username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []AdminUser{}
	for rows.Next() {
		account, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, account)
	}
	return list, rows.Err()
}

func (s Store) SetBranchAccess(ctx context.Context, user string, branches []string) (AdminUser, error) {
	id, err := uuid.Parse(user)
	if err != nil || branches == nil {
		return AdminUser{}, ErrInvalid
	}
	for _, branch := range branches {
		if !ValidCode(branch) {
			return AdminUser{}, ErrInvalid
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return AdminUser{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, migrate.WriteLock); err != nil {
		return AdminUser{}, err
	}
	const target = accountQuery + ` WHERE a.user_id=$1 AND u.deleted_at IS NULL`
	account, err := scanAccount(tx.QueryRowContext(ctx, target+` FOR UPDATE OF a`, id))
	if err != nil {
		return AdminUser{}, err
	}
	if !account.AccessEditable {
		return AdminUser{}, fmt.Errorf("%w: область системного администратора включает все объекты", ErrConflict)
	}
	// Comparing the count also detects duplicate branch IDs.
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM branches b JOIN actors a ON a.user_id=$2
 WHERE b.branch_id=ANY($1) AND `+actorTerritory, branches, id).Scan(&count); err != nil {
		return AdminUser{}, err
	}
	if count != len(branches) {
		return AdminUser{}, ErrInvalid
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM actor_branch_access WHERE user_id=$1`, id); err != nil {
		return AdminUser{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO actor_branch_access (user_id,branch_id)
 SELECT $1, branch_id FROM unnest($2::text[]) AS selected(branch_id)`, id, branches); err != nil {
		return AdminUser{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE actors SET branch_access_overridden=true WHERE user_id=$1`, id); err != nil {
		return AdminUser{}, err
	}
	account, err = scanAccount(tx.QueryRowContext(ctx, target, id))
	if err != nil {
		return AdminUser{}, err
	}
	return account, tx.Commit()
}
