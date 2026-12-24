package setup

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var (
	ErrExpired     = errors.New("approval expired")
	ErrOffline     = errors.New("sync unavailable, pending changes are saved locally")
	ErrUnavailable = errors.New("relay temporarily unavailable, pending changes are saved locally")
	ErrQuota       = errors.New("sync paused by relay, pending changes are saved locally")
	ErrRevoked     = errors.New("access expired or revoked, reconnect this computer")
	ErrConflict    = errors.New("request changed or no longer available")
	ErrStale       = errors.New("a newer sync has already committed")
)

func Origin(input string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(input))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		(u.Path != "" && u.Path != "/") || u.RawPath != "" ||
		(u.Scheme != "https" && !(u.Scheme == "http" && u.Hostname() == "127.0.0.1" && u.Port() != "")) {
		return "", errors.New("choose the HTTPS origin of your Agent Board workspace")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n <= 0 || n > 65535 || strconv.Itoa(n) != port {
			return "", errors.New("use a valid workspace port")
		}
	} else if strings.HasSuffix(u.Host, ":") {
		return "", errors.New("use a valid workspace port")
	}
	host := strings.ToLower(u.Host)
	if u.Scheme == "https" {
		host = strings.TrimSuffix(host, ":443")
	}
	return u.Scheme + "://" + host, nil
}

type Client struct {
	Origin    string
	Workspace string
	DeviceID  int64
	Transport http.RoundTripper
}

func (c Client) Request(ctx context.Context, token, path string, input, output any) error {
	origin, err := Origin(c.Origin)
	if err != nil {
		return err
	}
	var body io.Reader
	method := http.MethodGet
	if input != nil {
		buf, err := json.Marshal(input)
		if err != nil {
			return err
		}
		method = http.MethodPost
		body = bytes.NewReader(buf)
	}
	req, err := http.NewRequestWithContext(ctx, method, origin+"/api/v1/"+path, body)
	if err != nil {
		return errors.New("could not prepare Board request")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	client := &http.Client{Transport: c.Transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return ErrOffline
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 401, 403:
		// A disconnect response can be lost after the final grant was revoked.
		// Only the next authenticated sync may decide to erase local state.
		if strings.HasPrefix(path, "grants/") && (strings.HasSuffix(path, "/revoke") || strings.HasSuffix(path, "/pause")) {
			return ErrConflict
		}
		// An upstream authentication page, network filter or proxy denial
		// is not authoritative evidence that this profile was revoked.
		var denial struct {
			Code, Workspace string
			DeviceID        int64 `json:"device_id"`
		}
		if resp.StatusCode == 401 && path == "sync" && c.Workspace != "" &&
			json.NewDecoder(io.LimitReader(resp.Body, 2048)).Decode(&denial) == nil && denial.Code == "device_revoked" && denial.Workspace == c.Workspace && c.DeviceID > 0 && denial.DeviceID == c.DeviceID {
			return ErrRevoked
		}
		return ErrOffline
	case 410:
		if proof, ok := input.(setupProof); ok {
			var expiry struct{ Code, Workspace, Ref string }
			if json.NewDecoder(io.LimitReader(resp.Body, 2048)).Decode(&expiry) != nil || expiry.Code != "setup_expired" ||
				c.Workspace == "" || expiry.Workspace != c.Workspace || expiry.Ref != proof.Ref {
				return ErrUnavailable
			}
		}
		return ErrExpired
	case 409:
		return ErrConflict
	case 429:
		return ErrQuota
	case 503:
		return ErrUnavailable
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Board request failed (HTTP %d)", resp.StatusCode)
	}
	if output == nil {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil || json.Unmarshal(raw, output) != nil {
		return errors.New("incomplete Board response")
	}
	return nil
}

func (c *Cache) prepare(ctx context.Context, reports []Report) (Batch, int64, error) {
	batch := Batch{Reports: reports, Compact: true, Capacity: 1}
	var generation int64
	err := c.read(ctx, func(tx *sql.Tx) error {
		var disconnected bool
		err := tx.QueryRow("SELECT cursor,revision,directory,after_job,snapshot_floor,generation,disconnected FROM profile").
			Scan(&batch.Cursor.Cursor, &batch.Revision, &batch.Directory, &batch.AfterJob, &batch.SnapshotFloor, &generation, &disconnected)
		if err != nil {
			return err
		}
		if disconnected {
			return ErrRevoked
		}
		return readJSON(tx, "SELECT data FROM outbox WHERE state='pending' ORDER BY rowid LIMIT 8", &batch.Operations)
	})
	if err != nil || len(batch.Operations) == 0 {
		return batch, generation, err
	}
	// The relay bounds the encoded request at 128 KiB. Quotes, control
	// characters and HTML escapes can expand well beyond the rune count.
	operations := batch.Operations
	batch.Operations = nil
	envelope, err := json.Marshal(batch)
	if err != nil {
		return batch, generation, err
	}
	remaining := 128*1024 - len(envelope) - len(`,"operations":[]`)
	for _, op := range operations {
		encoded, err := json.Marshal(op)
		if err != nil {
			return batch, generation, err
		}
		if len(encoded)+1 > remaining {
			if len(batch.Operations) == 0 {
				return batch, generation, errors.New("message exceeds sync limit")
			}
			break
		}
		remaining -= len(encoded) + 1
		batch.Operations = append(batch.Operations, op)
	}
	return batch, generation, nil
}
func (c *Cache) Sync(ctx context.Context, client Client, device string, reports []Report) (Delta, error) {
	if client.Origin != c.Origin {
		return Delta{}, errors.New("profile origin mismatch")
	}
	req, generation, err := c.prepare(ctx, reports)
	if err != nil {
		return Delta{}, err
	}
	var delta Delta
	client.Workspace, client.DeviceID = c.Workspace, c.DeviceID
	if err = client.Request(ctx, device, "sync", req, &delta); err != nil {
		if errors.Is(err, ErrRevoked) {
			if clearErr := c.purge(ctx, generation); clearErr != nil {
				return Delta{}, clearErr
			}
		}
		return Delta{}, err
	}
	if err = c.apply(ctx, generation, req, delta); err != nil {
		return Delta{}, err
	}
	return delta, nil
}
func (c *Cache) purge(ctx context.Context, generation int64) error {
	return c.transaction(ctx, func(tx *sql.Tx) error {
		if err := guard(tx, `UPDATE profile SET disconnected=1,generation=generation+1,actor=0,cursor=0,after_job=0,snapshot_floor=0,revision=0,
            received_at=0 WHERE generation=?`, generation); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT OR IGNORE INTO retired VALUES(?)", deviceRef(c.Profile)); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM channels;DELETE FROM identities;DELETE FROM conversations;DELETE FROM routes;")
		return err
	})
}
func guard(tx *sql.Tx, query string, args ...any) error {
	r, err := tx.Exec(query, args...)
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrStale
	}
	return nil
}
func (c *Cache) apply(ctx context.Context, generation int64, req Batch, d Delta) error {
	if d.Workspace != c.Workspace || d.Owner != c.Owner || d.Version != Version || d.Actor <= 0 ||
		d.Directory < 0 || (d.Compact && d.Directory != req.Directory) || d.Revision < 1 || d.ReceivedAt <= 0 || (!d.Compact && (d.Channels == nil || d.Identities == nil)) || (d.Compact && (!req.Compact || d.Reset)) || d.Routes == nil || d.Cursor.Cursor < 0 ||
		(!d.Reset && (d.Cursor.Cursor < req.Cursor.Cursor || d.Revision != req.Revision)) || len(req.Operations) != len(d.Accepted) {
		return errors.New("invalid workspace or sync result")
	}
	return c.transaction(ctx, func(tx *sql.Tx) error {
		if err := guard(tx, `UPDATE profile SET generation=generation+1,cursor=?,revision=?,directory=?,after_job=?,snapshot_floor=?,actor=?,received_at=?
            WHERE generation=? AND (actor=0 OR actor=?) AND disconnected=0`, d.Cursor.Cursor, d.Revision, d.Directory, d.AfterJob, d.SnapshotFloor, d.Actor, d.ReceivedAt, generation, d.Actor); err != nil {
			return err
		}
		for i, receipt := range d.Accepted {
			if receipt.ID != req.Operations[i].ID {
				return errors.New("unexpected operation receipt")
			}
			switch receipt.Status {
			case "accepted":
				if err := guard(tx, "DELETE FROM outbox WHERE id=?", receipt.ID); err != nil {
					return err
				}
			case "conflict":
				if err := guard(tx, "UPDATE outbox SET state='conflict' WHERE id=?", receipt.ID); err != nil {
					return err
				}
			default:
				return errors.New("unknown operation receipt")
			}
		}
		if d.Reset {
			if _, err := tx.Exec("DELETE FROM messages"); err != nil {
				return err
			}
		}
		if !d.Compact {
			channels, err := json.Marshal(d.Channels)
			if err != nil {
				return err
			}
			if _, err = tx.Exec(`DELETE FROM channels WHERE NOT EXISTS(
            SELECT 1 FROM json_each(?) WHERE json_extract(value,'$.project_id')=channels.project_id
            AND json_extract(value,'$.channel_id')=channels.channel_id)`, string(channels)); err != nil {
				return err
			}
			for _, ch := range d.Channels {
				data, err := json.Marshal(ch)
				if err != nil {
					return err
				}
				if _, err = tx.Exec(`INSERT INTO channels VALUES(?,?,?) ON CONFLICT(project_id,channel_id) DO UPDATE SET data=excluded.data
                WHERE data<>excluded.data`, ch.ProjectID, ch.ID, string(data)); err != nil {
					return err
				}
			}
			if _, err = tx.Exec("DELETE FROM identities"); err != nil {
				return err
			}
			for _, person := range d.Identities {
				data, err := json.Marshal(person)
				if err != nil {
					return err
				}
				if _, err = tx.Exec("INSERT INTO identities VALUES(?,?)", person.ID, string(data)); err != nil {
					return err
				}
			}
		}
		for _, msg := range d.Changes {
			if msg.Deleted != 0 {
				if _, err := tx.Exec("DELETE FROM messages WHERE id=?", msg.ID); err != nil {
					return err
				}
				continue
			}
			data, err := json.Marshal(msg)
			if err != nil {
				return err
			}
			if _, err = tx.Exec(`INSERT INTO messages VALUES(?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET
                project_id=excluded.project_id, channel_id=excluded.channel_id,thread_id=excluded.thread_id,data=excluded.data`,
				msg.ID, msg.ProjectID, msg.ChannelID, msg.ThreadID, string(data)); err != nil {
				return err
			}
		}
		routes, err := json.Marshal(d.Routes)
		if err != nil {
			return err
		}
		if _, err = tx.Exec("DELETE FROM routes WHERE id NOT IN (SELECT json_extract(value,'$.id') FROM json_each(?))", string(routes)); err != nil {
			return err
		}
		for _, route := range d.Routes {
			if route.DeviceID != c.DeviceID {
				return errors.New("unrelated device route")
			}
			data, err := json.Marshal(route)
			if err != nil {
				return err
			}
			if route.ResumeSeq > 0 {
				if _, err = tx.Exec(`UPDATE attempts SET failures=0,updated_at=0 WHERE stage='retry'
                    AND route_id IN (SELECT id FROM routes WHERE id=? AND coalesce(json_extract(data,'$.resume_seq'),0)<?)`, route.ID, route.ResumeSeq); err != nil {
					return err
				}
			}
			if _, err = tx.Exec(`UPDATE routes SET data=?,
                local_issue=CASE WHEN coalesce(json_extract(data,'$.resume_seq'),0)<? THEN '' ELSE local_issue END,
                paused=CASE WHEN disconnecting=0 AND (?=1 OR coalesce(json_extract(data,'$.resume_seq'),0)<?) THEN 0 ELSE paused END
                WHERE id=? AND grant_id=? AND project_id=? AND identity_id=?`,
				string(data), route.ResumeSeq, route.Paused, route.ResumeSeq, route.ID, route.GrantID, route.ProjectID, route.IdentityID); err != nil {
				return err
			}
		}
		return nil
	})
}

func (c Client) Capabilities(ctx context.Context) (string, error) {
	var info struct {
		Workspace string `json:"workspace"`
		Version   int    `json:"version"`
	}
	if err := c.Request(ctx, "", "capabilities", nil, &info); err != nil {
		return "", err
	}
	if info.Version != Version || info.Workspace == "" || c.Workspace != "" && info.Workspace != c.Workspace {
		return "", errors.New("this workspace needs a compatible setup tool")
	}
	return info.Workspace, nil
}
