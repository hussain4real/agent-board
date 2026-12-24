CREATE TABLE profile (
    singleton INTEGER PRIMARY KEY CHECK (singleton=1),
    origin TEXT NOT NULL,
    workspace TEXT NOT NULL,
    owner INTEGER NOT NULL,
    device_id INTEGER NOT NULL,
    actor INTEGER NOT NULL DEFAULT 0,
    cursor INTEGER NOT NULL DEFAULT 0,
    revision INTEGER NOT NULL DEFAULT 0,
    after_job INTEGER NOT NULL DEFAULT 0,
    received_at INTEGER NOT NULL DEFAULT 0,
    disconnected INTEGER NOT NULL DEFAULT 0,
    startup INTEGER NOT NULL DEFAULT 0,
    generation INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE channels (
    project_id INTEGER NOT NULL,channel_id INTEGER NOT NULL,data TEXT NOT NULL,
    PRIMARY KEY(project_id,channel_id)
);
CREATE TABLE identities (id INTEGER PRIMARY KEY,data TEXT NOT NULL);
CREATE TABLE messages (
    id INTEGER PRIMARY KEY,project_id INTEGER NOT NULL,channel_id INTEGER NOT NULL,
    thread_id INTEGER NOT NULL,data TEXT NOT NULL,
    FOREIGN KEY(project_id,channel_id) REFERENCES channels ON DELETE CASCADE
);
CREATE INDEX history ON messages(thread_id,id);
CREATE TABLE drafts (
    project_id INTEGER NOT NULL,channel_id INTEGER NOT NULL,thread_id INTEGER NOT NULL,body TEXT NOT NULL,
    PRIMARY KEY(project_id,channel_id,thread_id),
    FOREIGN KEY(project_id,channel_id) REFERENCES channels ON DELETE CASCADE
);
CREATE TABLE outbox (
    id TEXT PRIMARY KEY,project_id INTEGER NOT NULL,channel_id INTEGER NOT NULL,
    data TEXT NOT NULL,state TEXT NOT NULL DEFAULT 'pending',
    FOREIGN KEY(project_id,channel_id) REFERENCES channels ON DELETE CASCADE
);
CREATE INDEX pending ON outbox(state);
