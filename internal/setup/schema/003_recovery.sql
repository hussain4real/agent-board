ALTER TABLE attempts ADD COLUMN failures INTEGER NOT NULL DEFAULT 0;
CREATE INDEX recoverable ON attempts(stage,route_id);
