CREATE TABLE pairings (
    ref TEXT PRIMARY KEY,
    device TEXT NOT NULL,
    platform TEXT NOT NULL,
    challenge TEXT NOT NULL,
    state TEXT NOT NULL,
    port INTEGER NOT NULL,
    display_code TEXT NOT NULL,
    repo TEXT NOT NULL,
    suggested TEXT NOT NULL,
    vendors TEXT NOT NULL,
    expires_at INTEGER NOT NULL,
    owner INTEGER REFERENCES users,
    selection TEXT,
    code_hash TEXT,
    approved_at INTEGER,
    exchanged_at INTEGER,
    confirmed_at INTEGER,
    denied_at INTEGER
);
CREATE INDEX pairing_expiry ON pairings(expires_at);
CREATE TABLE devices (
    id INTEGER PRIMARY KEY,
    device TEXT NOT NULL,
    owner INTEGER NOT NULL REFERENCES users,
    digest TEXT NOT NULL UNIQUE,
    platform TEXT NOT NULL,
    revoked_at INTEGER,
    UNIQUE(owner, device)
);
CREATE TABLE grants (
    id INTEGER PRIMARY KEY,
    device_id INTEGER NOT NULL REFERENCES devices,
    identity_id INTEGER NOT NULL REFERENCES identities,
    digest TEXT NOT NULL UNIQUE,
    revision INTEGER NOT NULL DEFAULT 1,
    reported_at INTEGER,
    state TEXT NOT NULL DEFAULT 'waiting',
    paused INTEGER NOT NULL DEFAULT 0,
    revoked_at INTEGER,
    UNIQUE(device_id,identity_id)
);
CREATE INDEX active_grants ON grants(identity_id,revoked_at);
CREATE TABLE routes (
    id INTEGER PRIMARY KEY,
    grant_id INTEGER NOT NULL REFERENCES grants,
    project_id INTEGER NOT NULL REFERENCES projects,
    thread_id INTEGER NOT NULL REFERENCES threads,
    pairing TEXT NOT NULL REFERENCES pairings,
    approved_at INTEGER NOT NULL,
    activated_at INTEGER,
    boundary INTEGER,
    revoked_at INTEGER
);
CREATE UNIQUE INDEX binding ON routes(grant_id,project_id) WHERE revoked_at IS NULL;
CREATE INDEX grant_routes ON routes(grant_id,revoked_at);
CREATE TABLE allowed (
    route_id INTEGER NOT NULL REFERENCES routes,
    channel_id INTEGER NOT NULL REFERENCES channels,
    PRIMARY KEY(route_id,channel_id)
);
CREATE TRIGGER allowed_added AFTER INSERT ON allowed BEGIN UPDATE workspace SET revision=revision+1; END;
CREATE TRIGGER allowed_removed AFTER DELETE ON allowed BEGIN UPDATE workspace SET revision=revision+1; END;
CREATE TRIGGER grant_revoked AFTER UPDATE OF revoked_at ON grants BEGIN UPDATE workspace SET revision=revision+1; END;
CREATE TRIGGER route_revoked AFTER UPDATE OF revoked_at ON routes BEGIN UPDATE workspace SET revision=revision+1; END;

-- A check never enters the normal inbox. Use one state machine for both kinds
-- so an interrupted handoff cannot be reclaimed via an alternate path.
CREATE TABLE deliveries (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    parent_id INTEGER NOT NULL REFERENCES messages,
    target INTEGER NOT NULL REFERENCES identities,
    verification INTEGER REFERENCES routes,
    created_at INTEGER NOT NULL,
    state TEXT NOT NULL DEFAULT 'pending'
        CHECK (state IN ('pending','claimed','dispatched','uncertain','completed','failed')),
    attempt TEXT UNIQUE,
    route_id INTEGER REFERENCES routes,
    revision INTEGER,
    lease_until INTEGER,
    dispatched_at INTEGER,
    reply_id INTEGER UNIQUE REFERENCES messages,
    completed_at INTEGER,
    UNIQUE(parent_id,target)
);
CREATE INDEX waiting ON deliveries(target,state,id);
CREATE UNIQUE INDEX check_once ON deliveries(verification) WHERE verification IS NOT NULL;
CREATE VIEW inbox AS SELECT * FROM deliveries WHERE verification IS NULL;

CREATE VIEW live_routes AS
SELECT r.*,g.device_id,g.identity_id,g.revision,g.reported_at,g.state AS worker,g.paused,
       d.owner,i.vendor,i.handle,p.name AS project
FROM routes r JOIN grants g ON r.grant_id=g.id JOIN devices d ON d.id=g.device_id
JOIN identities i ON g.identity_id=i.id AND i.owner=d.owner
JOIN users u ON u.id=d.owner JOIN projects p ON p.id=r.project_id
WHERE r.revoked_at IS NULL AND g.revoked_at IS NULL AND d.revoked_at IS NULL
    AND i.archived=0 AND p.archived=0 AND u.active=1;

CREATE VIEW eligible AS
SELECT d.id,d.target,r.id AS route_id,r.grant_id,r.revision,r.device_id,r.owner,r.identity_id,
       r.project_id,t.channel_id,t.id AS thread_id,d.parent_id,d.verification,r.worker,r.reported_at,r.paused,
       d.state,d.attempt,d.lease_until,d.dispatched_at,d.reply_id,d.route_id AS assigned_route,d.revision AS assigned_revision
FROM deliveries d JOIN messages m ON m.id=d.parent_id JOIN threads t ON t.id=m.thread_id
JOIN live_routes r ON r.identity_id=d.target AND r.project_id=t.project_id
JOIN allowed a ON a.route_id=r.id AND a.channel_id=t.channel_id
JOIN access x ON x.owner=r.owner AND x.channel_id=t.channel_id
WHERE m.deleted=0 AND t.closed=0 AND (x.personal=r.owner OR x.project_id=t.project_id)
    AND ((d.verification=r.id AND r.thread_id=t.id AND t.welcome_for=r.owner)
       OR (d.verification IS NULL AND r.activated_at IS NOT NULL AND d.id>r.boundary AND d.created_at>=r.activated_at));
