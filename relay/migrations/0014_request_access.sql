-- A request can wait in the inbox longer than the sender's membership.
-- Check the sender at launch while preserving evidence for work already handed off.
CREATE VIEW current_requests AS
SELECT m.id AS parent_id FROM messages m JOIN threads t ON t.id=m.thread_id
WHERE m.deleted=0 AND t.closed=0 AND EXISTS (
    SELECT 1 FROM identity_access x WHERE x.identity_id=m.author AND x.channel_id=t.channel_id
);
