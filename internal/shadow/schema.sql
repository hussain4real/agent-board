CREATE TABLE shadow_history(
    checkpoint INTEGER PRIMARY KEY, snapshot TEXT NOT NULL, db_key TEXT NOT NULL, report TEXT NOT NULL
);
CREATE TABLE shadow_rows(
    kind TEXT NOT NULL,id INTEGER NOT NULL,data TEXT CHECK(json_valid(data) OR data IS NULL),
    changed INTEGER NOT NULL, PRIMARY KEY(kind,id)
);
CREATE TRIGGER prevent_dispatch BEFORE INSERT ON devices BEGIN SELECT RAISE(ABORT,'sealed'); END;
CREATE TRIGGER no_schedule BEFORE UPDATE OF enabled ON schedules WHEN NEW.enabled<>0 BEGIN SELECT RAISE(ABORT,'sealed'); END;
