-- Internal reminders follow the work's due date; archive imports retain their original history.
CREATE FUNCTION sync_work_reminders() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE offset_days integer;
BEGIN
 IF TG_OP='INSERT' AND NEW.external_id IS NOT NULL THEN RETURN NEW; END IF;
 IF NEW.status IN ('completed','cancelled') THEN
  UPDATE work_reminders SET status='cancelled' WHERE work_id=NEW.work_id AND status='pending';
  RETURN NEW;
 END IF;
 IF TG_OP='UPDATE' AND NEW.due_date IS NOT DISTINCT FROM OLD.due_date THEN RETURN NEW; END IF;
 UPDATE work_reminders SET status='cancelled' WHERE work_id=NEW.work_id AND status='pending';
 IF NEW.due_date IS NOT NULL THEN
  FOREACH offset_days IN ARRAY ARRAY[3,0] LOOP
   INSERT INTO work_reminders(reminder_id,work_id,scheduled_on,days_before,status,channel)
   VALUES('local:'||NEW.work_id||':'||NEW.due_date||':'||offset_days,NEW.work_id,NEW.due_date-offset_days,offset_days,'pending','in_app')
   ON CONFLICT(reminder_id) DO UPDATE SET status='pending';
  END LOOP;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER work_reminder_schedule AFTER INSERT OR UPDATE OF due_date,status ON work_orders
FOR EACH ROW EXECUTE FUNCTION sync_work_reminders();
