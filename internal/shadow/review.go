package shadow

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

type Report struct {
	Generation  int64               `json:"checkpoint"`
	AsOf        string              `json:"source_time_utc"`
	Tables      map[string]Manifest `json:"inventory"`
	Counts      map[string]int64    `json:"projected"`
	Issues      map[string]int64    `json:"requires_review"`
	Quarantined int64               `json:"quarantined"`
	Pending     int64               `json:"pending"`
	Size        int64               `json:"bytes_including_indexes"`
	Projection  string              `json:"projection_sha256"`
}

var checks = map[string]string{
	"unsupported_messages":    `SELECT count(*) FROM messages WHERE length(body)>8192 OR length(CAST(body AS BLOB))>32768`,
	"metadata_or_attachments": `SELECT count(*) FROM shadow_rows WHERE kind='messages' AND data->>'has_metadata'`,
	"incomplete_replies": `SELECT count(*) FROM messages m JOIN shadow_rows s ON s.kind='messages' AND s.id=m.id
        WHERE s.data->>'reply_to_message_id' IS NOT m.parent_id`,
	"ambiguous_project": `SELECT count(*) FROM threads t JOIN channels c ON c.id=t.channel_id
        WHERE c.project_id IS NOT t.project_id`,
	"routing_disagreement": `SELECT count(*) FROM shadow_rows s JOIN threads t ON t.id=s.data->>'thread_id'
        WHERE s.kind='inbox_items' AND s.data->>'project_id' IS NOT NULL AND s.data->>'project_id' IS NOT t.project_id`,
	"manual_credentials_not_imported": `SELECT count(*) FROM shadow_rows WHERE kind='identities' AND data->>'manual'`,
	"external_wakes":                  `SELECT count(*) FROM shadow_rows WHERE kind IN ('identities','identity_projects') AND data->>'wake'`,
	"unresolved_automation": `SELECT count(*) FROM shadow_rows WHERE data IS NOT NULL AND
        ((kind='commands' AND data->>'is_enabled') OR kind IN ('github_integrations','jobs','failed_jobs')
         OR (kind='cloud_wakes' AND data->>'state' NOT IN ('completed','succeeded')))`,
	"unmapped_bindings": `SELECT count(*) FROM shadow_rows s WHERE s.kind='identity_projects' AND s.data IS NOT NULL
        AND (s.data->>'project_id' NOT IN (SELECT id FROM projects) OR s.data->>'identity_id' NOT IN (SELECT id FROM identities))`,
	"missing_members": `SELECT count(*) FROM shadow_rows s WHERE s.kind='channel_members' AND s.data IS NOT NULL
        AND NOT EXISTS (SELECT 1 FROM members m WHERE m.owner=s.data->>'user_id' AND m.channel_id=s.data->>'channel_id' AND m.role=s.data->>'role')`,
	"permission_differences": `SELECT count(*) FROM shadow_rows c CROSS JOIN users u
        WHERE c.kind='channels' AND c.data IS NOT NULL AND (
         (NOT c.data->>'is_archived' AND (NOT c.data->>'is_private' OR coalesce(c.data->>'created_by_user_id'=u.id,0) OR EXISTS(
            SELECT 1 FROM shadow_rows m WHERE m.kind='channel_members' AND m.data->>'channel_id'=c.id AND m.data->>'user_id'=u.id)))
          <> EXISTS(SELECT 1 FROM access x WHERE x.owner=u.id AND x.channel_id=c.id))`,
	"identity_permission_differences": `SELECT count(*) FROM shadow_rows c CROSS JOIN identities i
        WHERE c.kind='channels' AND c.data IS NOT NULL AND i.archived=0 AND (
         (NOT c.data->>'is_archived' AND (NOT c.data->>'is_private' OR coalesce(c.data->>'created_by_user_id'=i.owner,0) OR EXISTS(
            SELECT 1 FROM shadow_rows m WHERE m.kind='channel_members' AND m.data->>'channel_id'=c.id AND m.data->>'user_id'=i.owner)
          OR EXISTS(SELECT 1 FROM shadow_rows g WHERE g.kind='channel_identities' AND g.data->>'channel_id'=c.id AND g.data->>'identity_id'=i.id)))
          <> EXISTS(SELECT 1 FROM identity_access x WHERE x.identity_id=i.id AND x.channel_id=c.id))`,
}

func audit(tx *sql.Tx, r *Report) error {
	if err := sealed(tx); err != nil {
		return err
	}
	for _, src := range sources {
		manifest, ok := r.Tables[src.table]
		if !ok {
			return errors.New("missing source manifest")
		}
		if err := checkSourceManifest(tx, src.table, manifest); err != nil {
			return err
		}
	}
	r.Issues = map[string]int64{}
	r.Counts = map[string]int64{}
	for key, q := range checks {
		var n int64
		if err := tx.QueryRow(q).Scan(&n); err != nil {
			return fmt.Errorf("check %s: %w", key, err)
		}
		if n > 0 {
			r.Issues[key] = n
		}
	}
	h := sha256.New()
	for _, kind := range []string{"users", "identities", "projects", "channels", "channel_identities", "members", "threads", "messages", "deliveries", "schedules"} {
		rows, err := tx.Query("SELECT * FROM " + kind + " ORDER BY 1,2")
		if err != nil {
			return err
		}
		cols, err := rows.Columns()
		if err != nil {
			rows.Close()
			return err
		}
		vals := make([]any, len(cols))
		dest := make([]any, len(cols))
		for i := range vals {
			dest[i] = &vals[i]
		}
		var count int64
		for rows.Next() {
			if err = rows.Scan(dest...); err != nil {
				rows.Close()
				return err
			}
			data, err := json.Marshal(vals)
			if err != nil {
				rows.Close()
				return err
			}
			digest(h, count, kind+string(data))
			count++
		}
		if err = rows.Err(); err != nil {
			return err
		}
		r.Counts[kind] = count
		source := kind
		if kind == "deliveries" {
			source = "inbox_items"
		}
		if kind == "members" {
			continue
		}
		if lost := r.Tables[source].Rows - count; lost != 0 {
			r.Issues["unmapped_"+kind] = lost
		}
	}
	r.Projection = hex.EncodeToString(h.Sum(nil))
	if err := tx.QueryRow("SELECT count(*) FROM deliveries WHERE state='uncertain'").Scan(&r.Quarantined); err != nil {
		return err
	}
	if err := tx.QueryRow("SELECT count(*) FROM deliveries WHERE state='pending'").Scan(&r.Pending); err != nil {
		return err
	}
	return tx.QueryRow("SELECT page_size*page_count FROM pragma_page_size(),pragma_page_count()").Scan(&r.Size)
}

func sealed(tx *sql.Tx) error {
	var valid int
	if err := tx.QueryRow(`SELECT count(*) FROM workspace WHERE authority='shadow' AND id LIKE 'shadow-%'
        AND NOT EXISTS(SELECT 1 FROM grants) AND NOT EXISTS(SELECT 1 FROM devices)
        AND NOT EXISTS(SELECT 1 FROM routes) AND NOT EXISTS(SELECT 1 FROM pairings)
        AND NOT EXISTS(SELECT 1 FROM manual_bindings)
        AND NOT EXISTS(SELECT 1 FROM sessions) AND NOT EXISTS(SELECT 1 FROM invitations)
        AND NOT EXISTS(SELECT 1 FROM schedules WHERE enabled<>0)
        AND NOT EXISTS(SELECT 1 FROM identities WHERE token_hash IS NOT NULL)
        AND NOT EXISTS(SELECT 1 FROM deliveries WHERE attempt IS NOT NULL OR state NOT IN ('completed','pending','uncertain'))
        AND NOT EXISTS(SELECT 1 FROM pragma_foreign_key_check)`).Scan(&valid); err != nil || valid != 1 {
		return errors.New("invalid target or shadow is not sealed")
	}
	return nil
}
