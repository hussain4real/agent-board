// Package shadow rehearses a PostgreSQL migration in a sealed, local SQLite
// copy of the relay schema. Nothing here writes to the source or runs a relay.
package shadow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"strings"
)

// Fixed allowlist. In particular, never select account secrets, tokens,
// webhook destinations, job payloads or arbitrary metadata.
var sources = []struct{ table, fields string }{
	{"users", "name,email,provider,github_token_encrypted IS NOT NULL AS github_link"},
	{"identities", `handle,display_name,kind,vendor,coalesce(nullif(user_id,0),owner_user_id) AS owner,
        is_archived,token_hash IS NOT NULL AS manual,wake_url IS NOT NULL AS wake,
        last_seen_at,bridge_last_seen_at`},
	{"projects", "slug,name,github_repo,is_archived,default_branch,created_by_user_id"},
	{"identity_projects", "identity_id,project_id,status,last_seen_at,wake_url IS NOT NULL AS wake"},
	{"channels", "slug,name,is_archived,is_private,default_project_id,created_by_user_id,github_repo"},
	{"channel_members", "channel_id,user_id,role"},
	{"channel_identities", "channel_id,identity_id,added_by_user_id"},
	{"threads", `channel_id,title,status,created_by_identity_id,assignee_identity_id,project_id,
        github_repo,github_issue_number,github_sync_enabled,last_activity_at,created_at,updated_at`},
	{"messages", `thread_id,sender_identity_id,reply_to_message_id,kind,body,mentions_json,github_comment_id,
        metadata_json NOT IN ('','{}','null') AS has_metadata,created_at,updated_at`},
	{"inbox_items", `recipient_identity_id,message_id,thread_id,reason,state,claimed_at,lease_expires_at,acked_at,
        project_id,delegated_by_identity_id,delivery_stage,dispatched_at,retry_count,created_at,updated_at`},
	{"schedules", `name,cron_expr,timezone,channel_id,thread_id,sender_identity_id,target_identity_id,
        message_template,is_enabled,last_run_at,next_run_at,created_at,updated_at`},
	{"cloud_wakes", "inbox_id,retry_count,state,attempts,available_at,started_at"},
	{"github_integrations", "repo,default_channel_id,sync_issues,sync_comments,push_handoffs_only"},
	{"github_webhook_events", "event_name,repo,thread_id,message_id,created_at"},
	{"commands", "name,handler_type,target_identity_id,webhook_url IS NOT NULL AS webhook,is_enabled"},
	{"command_runs", "command_id,thread_id,trigger_message_id,triggered_by_identity_id,status,result_message_id,started_at,finished_at"},
	{"jobs", "queue,attempts,reserved_at,available_at,created_at"},
	{"failed_jobs", "queue,failed_at"},
}

func selectFields(fields string) string {
	names := strings.Split(fields, ",")
	for i, name := range names {
		name = strings.TrimSpace(name)
		if strings.HasSuffix(name, "_at") {
			names[i] = fmt.Sprintf("floor(extract(epoch from %s)*1000)::bigint AS %s", name, name)
		}
	}
	return strings.Join(names, ",")
}

type Manifest struct {
	Rows    int64  `json:"rows"`
	Digest  string `json:"sha256"`
	Changed int64  `json:"changed"`
	Deleted int64  `json:"deleted"`
}

func digest(h hash.Hash, id int64, data string) {
	fmt.Fprintf(h, "%d %d ", id, len(data))
	h.Write([]byte(data))
}
func capture(ctx context.Context, pg, tx *sql.Tx, table, fields string, checkpoint int64) (Manifest, error) {
	var m Manifest
	h := sha256.New()
	// Use a repeatable full scan to detect late commits, updates and removals.
	// Only the delta is persisted to the local inventory.
	query := "SELECT id,row_to_json(r)::text FROM (SELECT id," + selectFields(fields) + " FROM " + table + ") AS r ORDER BY id"
	rows, err := pg.QueryContext(ctx, query)
	if err != nil {
		return m, fmt.Errorf("source schema or read failed for %s", table)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var data string
		if err = rows.Scan(&id, &data); err != nil || id < 1 || id > 9007199254740991 {
			return m, errors.New("unsupported source ID or row")
		}
		if len(data) > 2_000_000 {
			return m, fmt.Errorf("%s row exceeds D1 limits", table)
		}
		if _, err = tx.Exec("INSERT INTO shadow_seen VALUES(?,?)", table, id); err != nil {
			return m, err
		}
		r, err := tx.Exec(`INSERT INTO shadow_rows(kind,id,data,changed) VALUES(?,?,?,?)
        ON CONFLICT(kind,id) DO UPDATE SET data=excluded.data,changed=excluded.changed
        WHERE data IS NOT excluded.data`, table, id, data, checkpoint)
		if err != nil {
			return m, err
		}
		n, err := r.RowsAffected()
		if err != nil {
			return m, err
		}
		m.Changed += n
		m.Rows++
		digest(h, id, data)
	}
	if err = rows.Err(); err != nil {
		return m, errors.New("source read interrupted")
	}
	m.Digest = hex.EncodeToString(h.Sum(nil))
	r, err := tx.Exec(`UPDATE shadow_rows SET data=NULL,changed=? WHERE kind=? AND data IS NOT NULL
    AND NOT EXISTS(SELECT 1 FROM shadow_seen s WHERE s.kind=shadow_rows.kind AND s.id=shadow_rows.id)`, checkpoint, table)
	if err != nil {
		return m, err
	}
	m.Deleted, err = r.RowsAffected()
	return m, err
}

func checkSourceManifest(tx *sql.Tx, kind string, m Manifest) error {
	rows, err := tx.Query("SELECT id,data FROM shadow_rows WHERE kind=? AND data IS NOT NULL ORDER BY id", kind)
	if err != nil {
		return err
	}
	defer rows.Close()
	var count int64
	h := sha256.New()
	for rows.Next() {
		var id int64
		var data string
		if err = rows.Scan(&id, &data); err != nil {
			return err
		}
		digest(h, id, data)
		count++
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if count != m.Rows || hex.EncodeToString(h.Sum(nil)) != m.Digest {
		return fmt.Errorf("shadow mismatch for %s", kind)
	}
	return nil
}
