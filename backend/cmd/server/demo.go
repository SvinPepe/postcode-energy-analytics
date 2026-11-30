package main

import (
	"context"
	_ "embed"
	"fmt"
	"os"

	"github.com/fastschema/fastschema/db"
	"github.com/fastschema/fastschema/fs"
)

//go:embed demo_works.sql
var demoWorks string

func seedRegionalDemoManagers(ctx context.Context, tx db.Client) error {
	for _, manager := range []struct{ region, passwordEnv string }{
		{"23", "DEMO_MANAGER_23_PASSWORD"},
		{"24", "DEMO_MANAGER_24_PASSWORD"},
		{"47", "DEMO_MANAGER_47_PASSWORD"},
	} {
		password := os.Getenv(manager.passwordEnv)
		if password == "" {
			continue
		}
		login := "manager-" + manager.region
		rows, err := tx.Query(ctx, `SELECT coalesce(a.role,'') AS role, coalesce(a.region_id,'') AS region_id
			FROM public.users u LEFT JOIN actors a ON a.user_id = u.id WHERE u.username = $1`, login)
		if err != nil {
			return err
		}
		if len(rows) > 0 {
			if len(rows) != 1 || rows[0].GetString("role") != "regional_manager" || rows[0].GetString("region_id") != manager.region {
				return fmt.Errorf("demo login %s is already assigned to another account", login)
			}
			continue
		}
		user, err := db.Builder[*fs.User](tx).Create(ctx, fs.Map{
			"username": login, "email": login + "@postcode.example", "provider": "local",
			"provider_id": login, "active": true, "password": password,
		})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO actors (user_id,role,region_id) VALUES ($1,'regional_manager',$2)", user.ID.String(), manager.region); err != nil {
			return err
		}
	}
	return nil
}

// The registry requires named owners for branch_details. These fictional owner
// records are inactive and have no password or grants; the five existing demo
// logins retain their roles and scopes. Creation is insert-only across restarts.
func prepareDemoOwners(ctx context.Context, tx db.Client) error {
	for _, owner := range []struct{ id, name, role string }{
		{"USR-DEMO-ANALYTICS-EMPLOYEE", "Ответственный демо-отделений", "employee"},
		{"USR-DEMO-ANALYTICS-MANAGER", "Руководитель демо-отделений", "branch_manager"},
	} {
		rows, err := tx.Query(ctx, "SELECT id::text AS user_id FROM public.users WHERE username=$1", owner.id)
		if err != nil {
			return err
		}
		var userID string
		if len(rows) == 0 {
			user, err := db.Builder[*fs.User](tx).Create(ctx, fs.Map{
				"username": owner.id, "email": owner.id + "@postcode.example", "provider": "local",
				"provider_id": owner.id, "active": false,
			})
			if err != nil {
				return err
			}
			userID = user.ID.String()
		} else {
			userID = rows[0].GetString("user_id")
		}
		if _, err := tx.Exec(ctx, "INSERT INTO actors(user_id,role) VALUES($1,$2) ON CONFLICT DO NOTHING", userID, owner.role); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO archive_users(external_id,user_id,display_name) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", owner.id, userID, owner.name); err != nil {
			return err
		}
	}
	return nil
}
