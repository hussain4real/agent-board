CREATE INDEX running_attempts ON deliveries(route_id,state) WHERE state IN ('dispatched','uncertain');
CREATE INDEX oauth_expiry ON oauth(expires_at);

-- A channel added to an already active route cannot enable old work.
ALTER TABLE allowed ADD COLUMN boundary INTEGER NOT NULL DEFAULT 0;
ALTER TABLE allowed ADD COLUMN approved_at INTEGER NOT NULL DEFAULT 0;
DROP VIEW eligible;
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
       OR (d.verification IS NULL AND r.activated_at IS NOT NULL AND d.id>r.boundary AND d.created_at>=r.activated_at
           AND d.id>a.boundary AND d.created_at>=a.approved_at));
