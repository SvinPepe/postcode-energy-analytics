-- Backfill open live requests which existed before the reminder trigger.
-- Archive work orders already carry their historical reminder schedule.
INSERT INTO work_reminders(reminder_id,work_id,scheduled_on,days_before,status,channel)
SELECT 'local:'||w.work_id||':'||w.due_date||':'||offset_days,w.work_id,w.due_date-offset_days,offset_days,'pending','in_app'
FROM work_orders w CROSS JOIN unnest(ARRAY[3,0]) AS offsets(offset_days)
WHERE w.external_id IS NULL AND w.due_date IS NOT NULL AND w.status IN ('requested','assigned','in_progress')
ON CONFLICT(reminder_id) DO NOTHING;
