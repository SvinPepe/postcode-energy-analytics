-- Statuses past assignment and planned works without an alert (docs/tasks/04-operations.md).
ALTER TABLE work_orders DROP CONSTRAINT IF EXISTS work_orders_status_check;
ALTER TABLE work_orders ADD CONSTRAINT work_orders_status_check
    CHECK (status IN ('requested', 'assigned', 'in_progress', 'completed', 'cancelled'));
ALTER TABLE work_orders ALTER COLUMN alert_id DROP NOT NULL;
