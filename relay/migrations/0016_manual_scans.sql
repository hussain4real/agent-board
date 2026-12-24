-- A position only affects discovery. It never claims or acknowledges an item.
CREATE TABLE manual_scans (
    identity_id INTEGER NOT NULL REFERENCES identities ON DELETE CASCADE,
    scope TEXT NOT NULL,
    last_id INTEGER NOT NULL CHECK(last_id>0),
    through_id INTEGER NOT NULL CHECK(through_id>last_id),
    touched_at INTEGER NOT NULL,
    PRIMARY KEY(identity_id,scope)
);
CREATE TRIGGER bound_manual_scans AFTER INSERT ON manual_scans BEGIN
    DELETE FROM manual_scans WHERE rowid IN (
        SELECT rowid FROM manual_scans WHERE identity_id=NEW.identity_id
        ORDER BY touched_at DESC,rowid DESC LIMIT -1 OFFSET 32
    );
END;
