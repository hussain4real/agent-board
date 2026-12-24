ALTER TABLE identities ADD COLUMN manual_status TEXT NOT NULL DEFAULT 'offline';
ALTER TABLE deliveries ADD COLUMN manual_worker TEXT;
ALTER TABLE deliveries ADD COLUMN manual_stage TEXT;
ALTER TABLE deliveries ADD COLUMN retry_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE deliveries ADD COLUMN claimed_at INTEGER;
CREATE TABLE manual_bindings (
    identity_id INTEGER NOT NULL REFERENCES identities,
    project_id INTEGER NOT NULL REFERENCES projects,
    status TEXT NOT NULL,
    last_seen_at INTEGER NOT NULL,
    PRIMARY KEY(identity_id,project_id)
);
CREATE INDEX bound_manually ON manual_bindings(project_id,identity_id);

-- Old clients may begin work immediately after a claim. Never reclaim one
-- on expiry through a different protocol if dispatch cannot be ruled out.
CREATE TRIGGER do_not_steal BEFORE UPDATE OF attempt,route_id ON deliveries
WHEN OLD.manual_worker IS NOT NULL AND NEW.route_id IS NOT NULL
BEGIN SELECT RAISE(ABORT,'board conflict'); END;

CREATE TRIGGER thread_details AFTER UPDATE OF title,closed ON threads BEGIN UPDATE workspace SET revision=revision+1; END;
