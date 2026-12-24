-- Imported schedules have no client operation ID.
ALTER TABLE schedules ADD COLUMN op_id TEXT;
CREATE UNIQUE INDEX schedule_operation ON schedules(owner, op_id);
