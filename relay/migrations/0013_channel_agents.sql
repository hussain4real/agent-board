-- A verification changes the request menu without expiring the history cursor.
ALTER TABLE workspace ADD COLUMN directory INTEGER NOT NULL DEFAULT 0;
CREATE TRIGGER route_activation AFTER UPDATE OF activated_at ON routes
WHEN NEW.activated_at IS NOT OLD.activated_at
BEGIN UPDATE workspace SET directory=directory+1; END;

CREATE VIEW channel_agents AS
SELECT r.identity_id,r.project_id,a.channel_id
FROM live_routes r JOIN allowed a ON a.route_id=r.id
JOIN access x ON x.owner=r.owner AND x.channel_id=a.channel_id
WHERE r.activated_at IS NOT NULL AND (x.personal=r.owner OR x.project_id=r.project_id);
