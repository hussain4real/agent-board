-- One database per workspace. Provisioning this schema alone cannot enable execution.
CREATE TABLE workspace (
    singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
    id TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    authority TEXT NOT NULL DEFAULT 'shadow' CHECK (authority IN ('shadow','pilot','fenced')),
    generation INTEGER NOT NULL DEFAULT 1,
    revision INTEGER NOT NULL DEFAULT 1,
    floor INTEGER NOT NULL DEFAULT 0,
    CHECK (authority <> 'pilot' OR id GLOB 'pilot-?*')
);
CREATE TRIGGER quarantine BEFORE UPDATE ON workspace
WHEN OLD.id <> NEW.id OR (OLD.authority = 'shadow' AND NEW.authority <> 'shadow')
    OR (OLD.authority <> NEW.authority AND NEW.generation <= OLD.generation)
BEGIN SELECT RAISE(ABORT, 'authority fenced'); END;

-- An unsuccessful conditional update is not an error in SQLite. Assertions make
-- a failed precondition roll back every dependent statement in the D1 batch.
CREATE VIEW assertion AS SELECT 1 AS valid;
CREATE TRIGGER guard INSTEAD OF INSERT ON assertion WHEN NOT coalesce(NEW.valid, 0)
BEGIN SELECT RAISE(ABORT, 'board conflict'); END;

CREATE TABLE users (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL,
    email TEXT NOT NULL UNIQUE COLLATE NOCASE,
    github_id TEXT UNIQUE,
    active INTEGER NOT NULL DEFAULT 1
);
CREATE TABLE identities (
    id INTEGER PRIMARY KEY,
    owner INTEGER NOT NULL REFERENCES users,
    handle TEXT NOT NULL UNIQUE COLLATE NOCASE,
    name TEXT NOT NULL,
    vendor TEXT NOT NULL,
    archived INTEGER NOT NULL DEFAULT 0,
    token_hash TEXT UNIQUE,
    last_seen_at INTEGER,
    bridge_last_seen_at INTEGER
);
CREATE UNIQUE INDEX human_owner ON identities(owner) WHERE vendor = 'human' AND archived = 0;
CREATE INDEX my_identities ON identities(owner, vendor);
CREATE TABLE invitations (
    digest TEXT PRIMARY KEY,
    email TEXT NOT NULL COLLATE NOCASE,
    expires_at INTEGER NOT NULL,
    used_at INTEGER
);
CREATE TABLE sessions (
    digest TEXT PRIMARY KEY,
    owner INTEGER NOT NULL REFERENCES users,
    expires_at INTEGER NOT NULL
);
CREATE INDEX sessions_expire ON sessions(expires_at);
CREATE TABLE auth_windows (bucket TEXT PRIMARY KEY, count INTEGER NOT NULL, expires_at INTEGER NOT NULL);
CREATE INDEX rate_expire ON auth_windows(expires_at);

CREATE TABLE projects (
    id INTEGER PRIMARY KEY,
    slug TEXT NOT NULL UNIQUE COLLATE NOCASE,
    name TEXT NOT NULL,
    repo TEXT COLLATE NOCASE,
    archived INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX by_repo ON projects(repo);
CREATE TABLE channels (
    id INTEGER PRIMARY KEY,
    slug TEXT NOT NULL UNIQUE COLLATE NOCASE,
    name TEXT NOT NULL,
    project_id INTEGER REFERENCES projects,
    private INTEGER NOT NULL DEFAULT 0,
    personal INTEGER UNIQUE REFERENCES users,
    CHECK (personal IS NULL OR (private = 1 AND project_id IS NULL))
);
CREATE INDEX project_channels ON channels(project_id);
CREATE TABLE members (
    channel_id INTEGER NOT NULL REFERENCES channels,
    owner INTEGER NOT NULL REFERENCES users,
    PRIMARY KEY (owner, channel_id)
);
CREATE VIEW access AS
SELECT u.id AS owner,c.id AS channel_id,c.project_id,c.personal
FROM users u JOIN channels c
LEFT JOIN projects p ON p.id = c.project_id
WHERE u.active = 1 AND coalesce(p.archived,0) = 0 AND
    (c.personal = u.id OR (c.personal IS NULL AND (c.private = 0 OR EXISTS
      (SELECT 1 FROM members m WHERE m.channel_id = c.id AND m.owner = u.id))));
CREATE TABLE threads (
    id INTEGER PRIMARY KEY,
    channel_id INTEGER NOT NULL REFERENCES channels,
    project_id INTEGER NOT NULL REFERENCES projects,
    title TEXT NOT NULL,
    welcome_for INTEGER REFERENCES users,
    source TEXT UNIQUE,
    closed INTEGER NOT NULL DEFAULT 0,
    UNIQUE(welcome_for,project_id)
);
CREATE INDEX by_channel ON threads(channel_id, id);
CREATE TABLE messages (
    id INTEGER PRIMARY KEY,
    thread_id INTEGER NOT NULL REFERENCES threads,
    author INTEGER NOT NULL REFERENCES identities,
    parent_id INTEGER REFERENCES messages,
    body TEXT NOT NULL,
    kind TEXT NOT NULL DEFAULT 'message',
    source TEXT UNIQUE,
    created_at INTEGER NOT NULL,
    version INTEGER NOT NULL DEFAULT 1,
    deleted INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX by_thread ON messages(thread_id, id);
CREATE TABLE changes (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    message_id INTEGER NOT NULL REFERENCES messages
);
CREATE TRIGGER posted AFTER INSERT ON messages BEGIN
    INSERT INTO changes(message_id) VALUES(NEW.id);
END;
CREATE TRIGGER edited AFTER UPDATE OF body,deleted ON messages BEGIN
    INSERT INTO changes(message_id) VALUES(NEW.id);
END;
CREATE TRIGGER permissions_granted AFTER INSERT ON members BEGIN UPDATE workspace SET revision=revision+1; END;
CREATE TRIGGER permissions_removed AFTER DELETE ON members BEGIN UPDATE workspace SET revision=revision+1; END;
CREATE TRIGGER permissions_updated AFTER UPDATE ON members BEGIN UPDATE workspace SET revision=revision+1; END;
CREATE TRIGGER channel_changed AFTER UPDATE ON channels BEGIN UPDATE workspace SET revision=revision+1; END;
CREATE TRIGGER project_changed AFTER UPDATE OF archived ON projects BEGIN UPDATE workspace SET revision=revision+1; END;

CREATE TABLE operations (
    actor INTEGER NOT NULL REFERENCES identities,
    op_id TEXT NOT NULL,
    digest TEXT NOT NULL,
    result INTEGER NOT NULL REFERENCES messages,
    PRIMARY KEY (actor, op_id)
);

CREATE TABLE schedules (
    id INTEGER PRIMARY KEY,
    owner INTEGER NOT NULL REFERENCES identities,
    target INTEGER NOT NULL REFERENCES identities,
    thread_id INTEGER NOT NULL REFERENCES threads,
    body TEXT NOT NULL,
    timezone TEXT NOT NULL,
    name TEXT NOT NULL,
    cron_expr TEXT NOT NULL,
    next_at INTEGER NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 1,
    version INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX due ON schedules(enabled, next_at);
CREATE TABLE occurrences (
    schedule_id INTEGER NOT NULL REFERENCES schedules,
    instant INTEGER NOT NULL,
    message_id INTEGER NOT NULL UNIQUE REFERENCES messages,
    PRIMARY KEY (schedule_id, instant)
);
