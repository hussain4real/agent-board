-- A missing folder or a locked conversation for one project must not
-- prevent independent projects on the same worker from receiving work.
ALTER TABLE routes ADD COLUMN issue TEXT NOT NULL DEFAULT '';
