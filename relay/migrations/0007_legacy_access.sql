ALTER TABLE channels ADD COLUMN archived INTEGER NOT NULL DEFAULT 0;
ALTER TABLE members ADD COLUMN role TEXT NOT NULL DEFAULT 'member';
CREATE TABLE channel_identities (
    channel_id INTEGER NOT NULL REFERENCES channels,
    identity_id INTEGER NOT NULL REFERENCES identities,
    PRIMARY KEY(identity_id,channel_id)
);
DROP VIEW access;
CREATE VIEW access AS
SELECT u.id AS owner,c.id AS channel_id,c.project_id,c.personal
FROM users u JOIN channels c
LEFT JOIN projects p ON p.id=c.project_id
WHERE u.active=1 AND c.archived=0 AND coalesce(p.archived,0)=0 AND
    (c.personal=u.id OR (c.personal IS NULL AND (c.private=0 OR EXISTS
      (SELECT 1 FROM members m WHERE m.channel_id=c.id AND m.owner=u.id))));

-- Explicit grants to a manual identity never grant access to its owner.
CREATE VIEW identity_access AS
SELECT i.id AS identity_id,x.channel_id,x.project_id FROM identities i
JOIN access x ON x.owner=i.owner WHERE i.archived=0
UNION ALL
SELECT i.id,c.id,c.project_id FROM identities i JOIN users u ON u.id=i.owner
JOIN channel_identities m ON m.identity_id=i.id JOIN channels c ON m.channel_id=c.id
LEFT JOIN projects p ON p.id=c.project_id
WHERE i.archived=0 AND u.active=1 AND c.archived=0 AND c.personal IS NULL AND coalesce(p.archived,0)=0
AND NOT EXISTS(SELECT 1 FROM access x WHERE x.owner=i.owner AND x.channel_id=c.id);
