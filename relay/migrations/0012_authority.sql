-- A deployment from an older generation must never become current again.
CREATE TRIGGER generation_guard BEFORE UPDATE OF generation ON workspace
WHEN NEW.generation < OLD.generation OR typeof(NEW.generation)<>'integer'
BEGIN SELECT RAISE(ABORT, 'authority fenced'); END;
CREATE TRIGGER retain_authority BEFORE DELETE ON workspace
BEGIN SELECT RAISE(ABORT, 'authority fenced'); END;
CREATE TRIGGER single_authority BEFORE INSERT ON workspace
WHEN EXISTS(SELECT 1 FROM workspace)
BEGIN SELECT RAISE(ABORT, 'authority fenced'); END;

CREATE INDEX invitation_expiry ON invitations(expires_at);
CREATE INDEX unconfirmed_expiry ON pairings(expires_at) WHERE confirmed_at IS NULL;
