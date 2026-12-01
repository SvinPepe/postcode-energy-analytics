-- Clarification workflow between regional/city managers and branch staff, plus default local work types.
INSERT INTO work_types(work_type, name) VALUES
    ('cleaning', 'Уборка'),
    ('inspection', 'Проверка и осмотр')
ON CONFLICT (work_type) DO NOTHING;

CREATE TABLE IF NOT EXISTS branch_clarifications (
    clarification_id uuid PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branches,
    resource_id text NOT NULL,
    period text NOT NULL CHECK (period ~ '^[0-9]{4}-(0[1-9]|1[0-2])$'),
    alert_id text NOT NULL,
    source_queue text NOT NULL CHECK (source_queue IN ('clarify_data', 'check_consumption')),
    reason_code text NOT NULL DEFAULT '',
    calculation_id text NOT NULL DEFAULT '',
    prompt text NOT NULL DEFAULT '',
    status text NOT NULL CHECK (status IN ('open', 'confirmed_zero', 'confirmed_context', 'reading_updated', 'escalated')),
    resolution_note text NOT NULL DEFAULT '',
    requested_by uuid,
    requested_at timestamptz NOT NULL DEFAULT now(),
    resolved_by uuid,
    resolved_at timestamptz,
    escalated_work_id uuid REFERENCES work_orders(work_id) ON DELETE SET NULL,
    UNIQUE (branch_id, resource_id, period)
);

CREATE INDEX IF NOT EXISTS branch_clarifications_branch_status ON branch_clarifications (branch_id, status, period);
