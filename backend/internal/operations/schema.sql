CREATE TABLE IF NOT EXISTS work_orders (
    work_id uuid PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branches,
    alert_id text UNIQUE NOT NULL,
    original_basis jsonb NOT NULL,
    status text NOT NULL DEFAULT 'requested' CHECK (status IN ('requested','assigned')),
    assignee text,
    due_date date
);
