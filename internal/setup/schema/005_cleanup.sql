CREATE TABLE retired (vault_ref TEXT PRIMARY KEY);
CREATE TRIGGER retire_grant AFTER DELETE ON routes BEGIN
    INSERT OR IGNORE INTO retired VALUES(OLD.vault_ref);
    DELETE FROM conversations WHERE identity_id=OLD.identity_id AND project_id=OLD.project_id;
END;
