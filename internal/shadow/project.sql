-- Full typed projection from the checkpoint. Rebuild only inside a sealed
-- transaction. Never promote this copy or infer a new project from a title.
DELETE FROM occurrences;
DELETE FROM schedules;
DELETE FROM deliveries;
DELETE FROM operations;
DELETE FROM changes;
DELETE FROM messages;
DELETE FROM threads;
DELETE FROM channel_identities;
DELETE FROM members;
DELETE FROM channels;
DELETE FROM projects;
DELETE FROM identities;
DELETE FROM users;

INSERT INTO users(id,name,email)
SELECT id,data->>'name',data->>'email' FROM shadow_rows WHERE kind='users' AND data IS NOT NULL;
INSERT INTO projects(id,slug,name,repo,archived)
SELECT id,data->>'slug',data->>'name',data->>'github_repo',data->>'is_archived'
FROM shadow_rows WHERE kind='projects' AND data IS NOT NULL;
INSERT INTO identities(id,owner,handle,name,vendor,archived,last_seen_at,bridge_last_seen_at)
SELECT id,data->>'owner',data->>'handle',data->>'display_name',
       CASE WHEN data->>'kind'='human' THEN 'human' ELSE data->>'vendor' END,
       data->>'is_archived',data->>'last_seen_at',data->>'bridge_last_seen_at'
FROM shadow_rows WHERE kind='identities' AND data IS NOT NULL AND data->>'owner' IN (SELECT id FROM users);
INSERT INTO channels(id,slug,name,project_id,private,archived)
SELECT id,data->>'slug',data->>'name',data->>'default_project_id',data->>'is_private',data->>'is_archived'
FROM shadow_rows WHERE kind='channels' AND data IS NOT NULL;

INSERT INTO members(channel_id,owner,role)
SELECT data->>'channel_id',data->>'user_id',data->>'role' FROM shadow_rows
WHERE kind='channel_members' AND data IS NOT NULL AND data->>'channel_id' IN (SELECT id FROM channels)
AND data->>'user_id' IN (SELECT id FROM users);
INSERT INTO members(channel_id,owner,role)
SELECT id,data->>'created_by_user_id','creator' FROM shadow_rows
WHERE kind='channels' AND data->>'is_private'=1 AND data->>'created_by_user_id' IN (SELECT id FROM users)
ON CONFLICT(owner,channel_id) DO NOTHING;
INSERT INTO channel_identities(channel_id,identity_id)
SELECT data->>'channel_id',data->>'identity_id' FROM shadow_rows WHERE kind='channel_identities'
AND data->>'channel_id' IN (SELECT id FROM channels) AND data->>'identity_id' IN (SELECT id FROM identities);

INSERT INTO threads(id,channel_id,project_id,title,closed)
SELECT t.id,c.id,p.id,t.data->>'title',t.data->>'status'<>'open'
FROM shadow_rows t JOIN channels c ON c.id=t.data->>'channel_id'
JOIN projects p ON p.id=coalesce(t.data->>'project_id',c.project_id)
WHERE t.kind='threads' AND t.data IS NOT NULL;
INSERT INTO messages(id,thread_id,author,body,kind,created_at)
SELECT s.id,t.id,i.id,s.data->>'body',s.data->>'kind',s.data->>'created_at'
FROM shadow_rows s JOIN threads t ON t.id=s.data->>'thread_id'
JOIN identities i ON i.id=s.data->>'sender_identity_id'
WHERE s.kind='messages' AND s.data IS NOT NULL AND s.data->>'created_at' IS NOT NULL ORDER BY s.id;
UPDATE messages SET parent_id=(SELECT m.id FROM shadow_rows s JOIN messages m ON m.id=s.data->>'reply_to_message_id'
    WHERE s.kind='messages' AND s.id=messages.id AND m.thread_id=messages.thread_id);

-- Retain exact source stage, lease and retry fields in shadow_rows. Fencing
-- blocks every claim here. Anything possibly handed off is quarantined.
INSERT INTO deliveries(id,parent_id,target,created_at,state,dispatched_at,completed_at,lease_until)
SELECT s.id,m.id,i.id,s.data->>'created_at',
    CASE WHEN s.data->>'state'='acked' THEN 'completed'
    WHEN s.data->>'state'='unread' AND s.data->>'delivery_stage'='pending'
        AND s.data->>'claimed_at' IS NULL AND s.data->>'dispatched_at' IS NULL AND s.data->>'retry_count'=0 THEN 'pending'
    ELSE 'uncertain' END,
    s.data->>'dispatched_at',s.data->>'acked_at',s.data->>'lease_expires_at'
FROM shadow_rows s JOIN messages m ON m.id=s.data->>'message_id' AND m.thread_id=s.data->>'thread_id'
JOIN identities i ON i.id=s.data->>'recipient_identity_id'
WHERE s.kind='inbox_items' AND s.data IS NOT NULL AND s.data->>'created_at' IS NOT NULL;
INSERT INTO schedules(id,owner,target,thread_id,body,name,timezone,cron_expr,next_at,enabled)
SELECT s.id,a.id,i.id,t.id,s.data->>'message_template',s.data->>'name',s.data->>'timezone',s.data->>'cron_expr',
       s.data->>'next_run_at',0
FROM shadow_rows s JOIN threads t ON t.id=s.data->>'thread_id' AND t.channel_id=s.data->>'channel_id'
JOIN identities a ON a.id=s.data->>'sender_identity_id' JOIN identities i ON i.id=s.data->>'target_identity_id'
WHERE s.kind='schedules' AND s.data IS NOT NULL AND s.data->>'next_run_at' IS NOT NULL;
