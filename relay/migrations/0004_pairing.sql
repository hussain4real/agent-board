ALTER TABLE pairings ADD COLUMN project_id INTEGER REFERENCES projects;
ALTER TABLE pairings ADD COLUMN startup INTEGER;
ALTER TABLE pairings ADD COLUMN device_hash TEXT;
ALTER TABLE pairings ADD COLUMN device_id INTEGER REFERENCES devices;
CREATE TABLE pairing_agents (
    ref TEXT NOT NULL REFERENCES pairings ON DELETE CASCADE,
    vendor TEXT NOT NULL,
    identity_id INTEGER NOT NULL REFERENCES identities,
    proposed TEXT,
    route_id INTEGER REFERENCES routes,
    PRIMARY KEY(ref,vendor)
);
CREATE TABLE pairing_channels (
    ref TEXT NOT NULL REFERENCES pairings ON DELETE CASCADE,
    channel_id INTEGER NOT NULL REFERENCES channels,
    PRIMARY KEY(ref,channel_id)
);
CREATE TABLE oauth (
    digest TEXT PRIMARY KEY,
    verifier TEXT NOT NULL,
    expires_at INTEGER NOT NULL,
    ref TEXT
);
