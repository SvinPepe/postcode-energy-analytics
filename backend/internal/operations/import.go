package operations

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"io"
	"io/fs"
	"strings"
)

// ImportArchive is insert-only and runs inside the migration/bootstrap transaction.
func ImportArchive(ctx context.Context, tx *sql.Tx, archive fs.FS) error {
	read := func(name string, fn func(map[string]string) error) error {
		f, err := archive.Open("postcode_energy_synthetic/data/operations/" + name + ".csv")
		if err != nil {
			return err
		}
		defer f.Close()
		reader := csv.NewReader(f)
		header, err := reader.Read()
		if err != nil {
			return err
		}
		header[0] = strings.TrimPrefix(header[0], "\ufeff")
		for line := 2; ; line++ {
			values, err := reader.Read()
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
			row := map[string]string{}
			for i, k := range header {
				row[k] = values[i]
			}
			if err = fn(row); err != nil {
				return fmt.Errorf("operations %s line %d: %w", name, line, err)
			}
		}
		return nil
	}
	if err := read("contractors", func(r map[string]string) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO contractors(contractor_id,region_id,name,work_type) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, r["contractor_id"], r["region_id"], r["name"], r["work_type"])
		return err
	}); err != nil {
		return err
	}
	if err := read("work_orders", func(r map[string]string) error {
		status, ok := map[string]string{"done": "completed", "planned": "assigned", "in_progress": "in_progress", "cancelled": "cancelled"}[r["status"]]
		if !ok {
			return fmt.Errorf("unknown status %q", r["status"])
		}
		id := uuid.NewSHA1(uuid.NameSpaceURL, []byte("postcode:work:"+r["work_id"])).String()
		raw, _ := json.Marshal(r)
		_, err := tx.ExecContext(ctx, `INSERT INTO work_orders(work_id,external_id,branch_id,original_basis,title,work_type,status,assignee,due_date,contractor_id,created_on,completed_on,source_alert_id,archive_metadata) VALUES($1,$2,$3,'{}',$4,$5,$6,(SELECT display_name FROM archive_users WHERE external_id=$7),$8,NULLIF($9,''),$10,NULLIF($11,'')::date,NULLIF($12,''),$13) ON CONFLICT DO NOTHING`, id, r["work_id"], r["branch_id"], r["title"], r["work_type"], status, r["assigned_to_user_id"], r["due_on"], r["contractor_id"], r["created_on"], r["completed_on"], r["source_alert_id"], string(raw))
		return err
	}); err != nil {
		return err
	}
	return read("reminders", func(r map[string]string) error {
		status := r["status"]
		if status == "scheduled" {
			status = "pending"
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO work_reminders(reminder_id,work_id,recipient_user_id,scheduled_on,days_before,status,channel) VALUES($1,(SELECT work_id FROM work_orders WHERE external_id=$2),$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, r["reminder_id"], r["work_id"], r["recipient_user_id"], r["scheduled_on"], r["days_before"], status, r["channel"])
		return err
	})
}
