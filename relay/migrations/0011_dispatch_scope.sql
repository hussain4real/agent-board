-- Pin the originating scope when work is created. Moving its thread cannot
-- confer launch permission, and unrelated backlogs do not inflate each poll.
ALTER TABLE deliveries ADD COLUMN source_project INTEGER;
ALTER TABLE deliveries ADD COLUMN source_channel INTEGER;
UPDATE deliveries SET (source_project,source_channel)=(
    SELECT t.project_id,t.channel_id FROM messages m JOIN threads t ON t.id=m.thread_id WHERE m.id=deliveries.parent_id
);
CREATE TRIGGER delivery_scope AFTER INSERT ON deliveries BEGIN
    UPDATE deliveries SET (source_project,source_channel)=(
        SELECT t.project_id,t.channel_id FROM messages m JOIN threads t ON t.id=m.thread_id WHERE m.id=NEW.parent_id
    ) WHERE id=NEW.id;
END;
CREATE INDEX pending_scope ON deliveries(target,source_project,source_channel,id)
    WHERE verification IS NULL AND manual_worker IS NULL AND dispatched_at IS NULL AND state IN ('pending','claimed');
DROP VIEW eligible;
CREATE VIEW eligible AS
SELECT d.id,d.target,r.id AS route_id,r.grant_id,r.revision,r.device_id,r.owner,r.identity_id,
       r.project_id,t.channel_id,t.id AS thread_id,d.parent_id,d.verification,r.worker,r.reported_at,r.paused,
       d.state,d.attempt,d.lease_until,d.dispatched_at,d.reply_id,d.route_id AS assigned_route,d.revision AS assigned_revision
FROM deliveries d JOIN messages m ON m.id=d.parent_id JOIN threads t ON t.id=m.thread_id
JOIN live_routes r ON r.identity_id=d.target AND r.project_id=t.project_id
JOIN allowed a ON a.route_id=r.id AND a.channel_id=t.channel_id
JOIN access x ON x.owner=r.owner AND x.channel_id=t.channel_id
WHERE d.source_project=t.project_id AND d.source_channel=t.channel_id AND m.deleted=0 AND t.closed=0
    AND (x.personal=r.owner OR x.project_id=t.project_id)
    AND ((d.verification=r.id AND r.thread_id=t.id AND t.welcome_for=r.owner)
       OR (d.verification IS NULL AND r.activated_at IS NOT NULL AND d.id>r.boundary AND d.created_at>=r.activated_at
           AND d.id>a.boundary AND d.created_at>=a.approved_at));
