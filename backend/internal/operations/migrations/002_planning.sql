CREATE TABLE contractors (
 contractor_id text PRIMARY KEY, region_id text NOT NULL REFERENCES regions,
 name text NOT NULL, work_type text NOT NULL REFERENCES work_types
);
ALTER TABLE work_orders
 ADD COLUMN external_id text UNIQUE,
 ADD COLUMN title text NOT NULL DEFAULT '',
 ADD COLUMN work_type text REFERENCES work_types,
 ADD COLUMN contractor_id text REFERENCES contractors,
 ADD COLUMN result text NOT NULL DEFAULT '',
 ADD COLUMN created_on date NOT NULL DEFAULT CURRENT_DATE,
 ADD COLUMN completed_on date,
 ADD COLUMN source_alert_id text,
 ADD COLUMN archive_metadata jsonb;
CREATE TABLE work_reminders (
 reminder_id text PRIMARY KEY, work_id uuid NOT NULL REFERENCES work_orders ON DELETE CASCADE,
 recipient_user_id text, scheduled_on date NOT NULL, days_before integer NOT NULL CHECK(days_before>=0),
 status text NOT NULL CHECK(status IN ('pending','sent','cancelled')), channel text NOT NULL
);
CREATE INDEX work_due ON work_orders(due_date,branch_id);
