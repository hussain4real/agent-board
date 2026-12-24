CREATE TABLE routes (
    id INTEGER PRIMARY KEY,grant_id INTEGER NOT NULL,identity_id INTEGER NOT NULL,project_id INTEGER NOT NULL,
    folder TEXT NOT NULL,vault_ref TEXT NOT NULL,data TEXT NOT NULL,paused INTEGER NOT NULL DEFAULT 0,
    disconnecting INTEGER NOT NULL DEFAULT 0,UNIQUE(identity_id,project_id)
);
CREATE TABLE attempts (
    job_id INTEGER PRIMARY KEY,route_id INTEGER NOT NULL REFERENCES routes ON DELETE CASCADE,
    attempt TEXT NOT NULL UNIQUE,stage TEXT NOT NULL,job TEXT NOT NULL,
    reply TEXT NOT NULL DEFAULT '',updated_at INTEGER NOT NULL
);
CREATE TABLE conversations (
    identity_id INTEGER NOT NULL,project_id INTEGER NOT NULL,folder TEXT NOT NULL,thread_id INTEGER NOT NULL,
    vendor_session TEXT NOT NULL,PRIMARY KEY(identity_id,project_id,folder,thread_id)
);
